"""Render the M4 text and image books as standalone HTML and packaged XHTML."""
import base64
import hashlib
import json
import subprocess
import sys
import zipfile

sys.dont_write_bytecode = True
from m2_render import ROOT, run
from m4_verify import prepare


MEASURE = """(async () => {
    await document.fonts.ready;
    await Promise.all(Array.from(document.images, img => img.decode()));
    const book = document.querySelector('main') || document.body;
    const rect = el => {
        const {x, y, width, height} = el.getBoundingClientRect();
        return {x, y, width, height};
    };
    const elements = Array.from(book.querySelectorAll('h1,h2,em,strong,p a,ul > li,blockquote,pre code'), el =>
        ({tag: el.localName, text: el.textContent.trim(), rect: rect(el)}));
    const css = (sel, prop) => {
        const el = book.querySelector(sel);
        return el && getComputedStyle(el)[prop];
    };
    return {
        viewport: [innerWidth, innerHeight, devicePixelRatio],
        writing: getComputedStyle(book).writingMode,
        elements, italic: css('em', 'fontStyle'), weight: css('strong', 'fontWeight'),
        listStyle: css('ul li', 'listStyleType'), codeFont: css('pre code', 'fontFamily'),
        href: book.querySelector('p a')?.getAttribute('href'),
        images: Array.from(document.images, img =>
            ({alt: img.alt, size: [img.naturalWidth, img.naturalHeight], rect: rect(img)}))
    };
})()"""


def check_text(result):
    expected = [('h1', '波止場の写生帳'), ('h2', '灯の棚'), ('em', '赤'), ('strong', '白'),
                ('a', '灯の記録'), ('li', '白い帆'), ('li', '青い帆'),
                ('blockquote', '潮を待つ。'), ('code', 'lamp = 3')]
    elements = result['elements']
    assert [(e['tag'], e['text']) for e in elements] == expected, elements
    boxes = [e['rect'] for e in elements]
    for box in boxes:
        assert box['width'] > 0 and box['height'] > 0, box
    lines = [boxes[i] for i in (0, 1, 2, 5, 6, 7, 8)]
    assert all(a['y'] + a['height'] <= b['y'] for a, b in zip(lines, lines[1:])), lines
    assert boxes[2]['x'] < boxes[3]['x'] < boxes[4]['x'], boxes
    assert result['italic'] == 'italic' and int(result['weight']) >= 700, result
    assert result['listStyle'] == 'disc' and 'monospace' in result['codeFont'], result
    assert result['href'] == 'https://example.invalid/harbor', result


def check_pages(tab, page, result):
    images = result['images']
    assert [i['alt'] for i in images] == ['page2.png', 'page10.jpg'], images
    assert all(i['size'] == [96, 64] and
               [i['rect'][k] for k in ('width', 'height')] == [96, 64] for i in images), images
    assert images[0]['rect']['y'] + 64 <= images[1]['rect']['y'], images
    sources = tab.eval("Array.from(document.images, img => img.getAttribute('src'))")
    for src, img, original in zip(sources, images, ('signal.png', 'roof.jpg')):
        data = (base64.b64decode(src.split(',', 1)[1], validate=True) if src.startswith('data:')
                else (page.parent / src).read_bytes())
        assert data == (ROOT / 'testdata/m2/assets' / original).read_bytes(), img
        img['sha256'] = hashlib.sha256(data).hexdigest()


def measure(tab, binary, work, out):
    prepare(work)
    for source, book in [('markdown', ROOT / 'testdata/m4/harbor.md'),
                         ('html', ROOT / 'testdata/m4/harbor.html'), ('cbz', work / 'pages.cbz')]:
        for fmt in ('html', 'epub'):
            name = f'{source}-{fmt}'
            artifact = work / f'{name}.{fmt}'
            subprocess.run([binary, 'convert', book, '--from', source, '--to', fmt,
                            '--writing-mode', 'horizontal', '-o', artifact], check=True)
            page = nav = artifact
            if fmt == 'epub':
                with zipfile.ZipFile(artifact) as archive:
                    archive.extractall(work / name)
                page = work / name / 'EPUB/content.xhtml'
                nav = page.with_name('nav.xhtml')
            tab.open(page)
            result = tab.eval(MEASURE)
            assert result['viewport'] == [1024, 768, 1] and result['writing'] == 'horizontal-tb', result
            if source == 'cbz':
                check_pages(tab, page, result)
            else:
                check_text(result)
            screenshot = base64.b64decode(tab.call('Page.captureScreenshot', format='png')['data'])
            (out / f'{name}.png').write_bytes(screenshot)
            if source != 'cbz':
                tab.open(nav)
                link = "Array.from(document.querySelectorAll('nav a')).find(a => a.textContent === '灯の棚')"
                destination = tab.eval(link + '.href')
                tab.eval(link + '.click()')
                tab.loaded(destination)
                result['tocTarget'] = tab.eval("document.querySelector('h2:target').textContent")
                assert result['tocTarget'] == '灯の棚'
            result['artifactSHA256'] = hashlib.sha256(artifact.read_bytes()).hexdigest()
            result['screenshotSHA256'] = hashlib.sha256(screenshot).hexdigest()
            print(name, json.dumps(result, ensure_ascii=False))


if __name__ == '__main__':
    run(measure, __doc__)
