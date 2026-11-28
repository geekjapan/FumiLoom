"""Open fixture EPUBs in calibre's standalone viewer and inspect its rendered pages."""
import argparse
import base64
import hashlib
import json
import os
import platform
import plistlib
import socket
import subprocess
import sys
import tempfile
import time
import urllib.request
from contextlib import contextmanager
from pathlib import Path

sys.dont_write_bytecode = True
from m2_render import ROOT, Tab, connect
from m3_render import MEASURE as ADVANCED


def wait(read, predicate, description, timeout=45):
    deadline = time.monotonic() + timeout
    last = None
    while time.monotonic() < deadline:
        try:
            last = read()
            if predicate(last):
                return last
        except (LookupError, OSError, ValueError):
            pass
        time.sleep(.15)
    raise RuntimeError(f"{description}: last observation {last!r}")


@contextmanager
def book_view(viewer, book, at, work):
    with tempfile.TemporaryDirectory(dir=work) as profile:
        env = os.environ.copy()
        for variable, sub in [('CALIBRE_CONFIG_DIRECTORY', 'config'), ('CALIBRE_TEMP_DIR', 'temp'),
                         ('CALIBRE_CACHE_DIRECTORY', 'cache')]:
            folder = Path(profile) / sub
            folder.mkdir()
            env[variable] = str(folder)
        settings = {'old_prefs_migrated': True, 'session_data': {'controls_help_shown_count': 10,
                                     'controls_help_shown_count_rtl_page_progression': 10,
                                     'standalone_misc_settings': {'remember_last_read': False,
                                                                  'save_annotations_in_ebook': False}}}
        (Path(profile) / 'config/viewer-webengine.json').write_text(json.dumps(settings))
        with socket.socket() as sock:
            sock.bind(('127.0.0.1', 0))
            port = sock.getsockname()[1]
        env['CALIBRE_OVERRIDE_LANG'] = 'en'
        env['QTWEBENGINE_REMOTE_DEBUGGING'] = f'127.0.0.1:{port}'
        with subprocess.Popen([viewer, '--new-instance', '--open-at', 'toc:' + at, book], env=env,
                              stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL) as proc:
            try:
                def targets():
                    if proc.poll() is not None:
                        raise RuntimeError(f"ebook-viewer exited with {proc.returncode}")
                    with urllib.request.urlopen(f'http://127.0.0.1:{port}/json/list', timeout=1) as f:
                        return [e for e in json.load(f) if e['url'].startswith('clbr://internal.invalid/')]
                target = wait(targets, bool, 'calibre viewer', 90)[0]
                with connect(target['webSocketDebuggerUrl']) as connection:
                    tab = Tab(connection)
                    def in_book(js):
                        tree = tab.call('Page.getFrameTree')['frameTree']
                        frame = next((child['frame'] for child in tree.get('childFrames', [])
                                      if child['frame']['url'].startswith('clbr://internal.sandbox/book/')), None)
                        if frame is None:
                            return None
                        ctx = tab.call('Page.createIsolatedWorld', frameId=frame['id'],
                                       worldName='reader-observation')['executionContextId']
                        reply = tab.call('Runtime.evaluate', contextId=ctx, expression=js,
                                         awaitPromise=True, returnByValue=True)
                        if 'exceptionDetails' in reply:
                            raise ValueError(reply['exceptionDetails'])
                        return reply['result'].get('value')
                    wait(lambda: in_book("[...document.querySelectorAll('h1,h2,h3')].map(e=>e.textContent)"),
                         lambda headings: headings and at in headings, at)
                    def ready():
                        ui = tab.eval("document.body.innerText")
                        if 'Press any key' in ui:
                            key(tab, 'Shift', 'ShiftLeft', 16)
                            return False
                        return bool(tab.eval("location.hash.startsWith('#bookpos=')"))
                    wait(ready, bool, 'reader controls ready')
                    time.sleep(.5)
                    yield tab, in_book
            finally:
                proc.terminate()


def key(tab, name, code, virtual, modifiers=0):
    for typ in ['keyDown', 'keyUp']:
        tab.call('Input.dispatchKeyEvent', type=typ, key=name, code=code,
                 windowsVirtualKeyCode=virtual, modifiers=modifiers)


def snapshot(tab, out, name):
    png = base64.b64decode(tab.call('Page.captureScreenshot', format='png')['data'])
    (out / (name + '.png')).write_bytes(png)
    return hashlib.sha256(png).hexdigest()


BASIC = """(async () => {
    await document.fonts.ready;
    await Promise.all(Array.from(document.images, im => im.decode()));
    const style = e => getComputedStyle(document.querySelector(e));
    const rect = e => { const r = e.getBoundingClientRect(); return [r.x,r.y,r.width,r.height]; };
    const glyph = i => { const r = document.createRange(), n = document.querySelector('p').firstChild;
        r.setStart(n, i); r.setEnd(n, i+1); return rect(r); };
    return {heading: document.querySelector('h1').innerText, writing: style('p').writingMode,
        font: style('p').fontFamily, size: parseFloat(style('p').fontSize), glyphs: [glyph(0),glyph(1)],
        indent: parseFloat(style('.combine').getPropertyValue('font-size')),
        indentMargin: parseFloat(getComputedStyle(document.querySelector('.combine').closest('p')).marginInlineStart),
        combine: style('.combine').textCombineUpright, emphasis: style('.dot').textEmphasisStyle,
        ruby: document.querySelector('rt').innerText, image: [document.images[0].naturalWidth,document.images[0].naturalHeight],
        viewport: [innerWidth,innerHeight,devicePixelRatio]};
})()"""


def internal_link(viewer, binary, work):
    source = work / 'chapters.md'
    source.write_text('# 出発\n\n[到着へ](#heading-2)\n\n# 到着\n\n灯台が見える。\n')
    book = work / 'chapters.epub'
    subprocess.run([binary, 'convert', source, '--from', 'markdown', '--to', 'epub', '-o', book], check=True)
    with book_view(viewer, book, '出発', work) as (tab, read):
        anchor = read("document.querySelector('a').getBoundingClientRect().toJSON()")
        frame = tab.eval("document.querySelector('iframe').getBoundingClientRect().toJSON()")
        x = frame['x'] + anchor['x'] + anchor['width'] / 2
        y = frame['y'] + anchor['y'] + anchor['height'] / 2
        for event in ['mousePressed', 'mouseReleased']:
            tab.call('Input.dispatchMouseEvent', type=event, button='left', clickCount=1, x=x, y=y)
        text = wait(lambda: read("document.body.innerText"), lambda t: t and '灯台が見える。' in t,
                    'follow internal link')
        return {'source': '出発', 'link': '到着へ', 'destination': text.strip()}


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument('viewer', type=Path)
    ap.add_argument('output', type=Path)
    args = ap.parse_args()
    args.output.mkdir(parents=True, exist_ok=True)
    version = subprocess.check_output([args.viewer, '--version'], text=True).strip()
    if not version and platform.system() == 'Darwin':
        plist = args.viewer.resolve().parents[1] / 'Info.plist'
        with plist.open('rb') as stream:
            version = 'calibre ' + plistlib.load(stream)['CFBundleShortVersionString']
    if not version:
        raise RuntimeError('Could not identify the installed calibre version')
    report = {'os': platform.platform(), 'viewer': version, 'books': {}}
    with tempfile.TemporaryDirectory() as directory:
        work = Path(directory)
        binary = work / 'fumiloom'
        subprocess.run(['go', 'build', '-o', binary, './cmd/fumiloom'], cwd=ROOT, check=True)
        for part, heading in [('m2', '朝の信号所'), ('m3', '朝の校合')]:
            for mode in ['horizontal', 'vertical']:
                name = f'{part}-{mode}'
                book = work / (name + '.epub')
                source = ROOT / 'testdata' / part
                extra = ['--resource-root', source] if part == 'm2' else ['--gaiji-map', source/'gaiji.tsv']
                subprocess.run([binary, 'convert', source/'book.txt', '--from', 'aozora', '--to',
                                'epub', '--writing-mode', mode, *extra, '-o', book], check=True)
                receipt = {'epubSHA256': hashlib.sha256(book.read_bytes()).hexdigest()}
                with book_view(args.viewer, book, heading, work) as (tab, read):
                    if part == 'm2':
                        r = read(BASIC)
                        assert r['ruby'] == 'ひ' and r['combine'] == 'all' and 'dot' in r['emphasis'], r
                        assert r['image'] == [96, 64] and abs(r['indentMargin'] - 2*r['indent']) < 1, r
                        first, second = r['glyphs']
                        axis = 1 if mode == 'vertical' else 0
                        assert second[axis] > first[axis] and abs(second[1-axis] - first[1-axis]) < 1, r
                    else:
                        r = read(ADVANCED)
                        assert [g['text'] for g in r['groups']] == ['12','34よん']
                        assert all(g['boxes'] == 1 for g in r['groups'])
                        assert [(a['base'], a['reading']['text']) for a in r['ruby']] == [('4','よん'),('峰星','みねぼし')]
                        a,b = r['warichu']
                        assert (a['text'], b['text']) == ('前','後')
                        axis = 'x' if mode == 'vertical' else 'y'
                        assert (a['rect'][axis] - b['rect'][axis]) * (1 if mode=='vertical' else -1) > 0
                        mark = r['marks'][0]
                        assert [mark[k]['text'] for k in ('kanbun-base','okurigana','kaeriten')] == ['渡','ル','二']
                        r['ivs'] = read("document.body.textContent.includes('葛󠄀')")
                        assert r['ivs']
                    assert r['writing'] == ('vertical-rl' if mode=='vertical' else 'horizontal-tb'), r
                    receipt['layout'] = r
                    receipt['screenshotSHA256'] = snapshot(tab, args.output, name)
                    if part == 'm2' and mode == 'horizontal':
                        col = "parseFloat(getComputedStyle(document.body).columnWidth)"
                        one = read(col)
                        key(tab, ']', 'BracketRight', 221, 2)
                        two = wait(lambda: read(col), lambda w: w and w < one*.7, 'two-column spread')
                        receipt['columnWidthChange'] = [one, two]
                        key(tab, '[', 'BracketLeft', 219, 2)
                        wait(lambda: read(col), lambda w: w == one, 'single column')
                    size_expr = "parseFloat(getComputedStyle(document.querySelector('p')).fontSize)"
                    before = read(size_expr)
                    key(tab, '+', 'Equal', 187, 2)
                    after = wait(lambda: read(size_expr), lambda x: x and x > before, 'font enlargement')
                    receipt['fontSizeChange'] = [before, after]
                    if part == 'm3':
                        key(tab, '0', 'Digit0', 48, 2)
                        wait(lambda: read(size_expr), lambda x: x == before, 'font reset')
                        key(tab, 'PageDown', 'PageDown', 34)
                        expr = "document.querySelector('h1')?.innerText"
                        dest = wait(lambda: read(expr), lambda s: s=='午後の照合', 'next chapter')
                        key(tab, 'PageUp', 'PageUp', 33)
                        back = wait(lambda: read(expr), lambda s: s==heading, 'previous chapter')
                        receipt['pageNavigation'] = [heading, dest, back]
                    if part == 'm2':
                        for _ in range(6):
                            if read("document.querySelector('h1')?.textContent") == '夜の信号所':
                                break
                            key(tab, 'PageDown', 'PageDown', 34)
                            time.sleep(.6)
                        dest = wait(lambda: read("document.querySelector('h1')?.textContent"),
                                    lambda s: s == '夜の信号所', 'second chapter')
                        dims = read("(async()=>{const i=document.querySelector('img');await i.decode();return [i.naturalWidth,i.naturalHeight]})()")
                        assert dims == [96,64]
                        receipt.update(secondHeading=dest, secondPhoto=dims)
                report['books'][name] = receipt
                print(name, 'verified', flush=True)
        report['internalLink'] = internal_link(args.viewer, binary, work)
    (args.output/'calibre.json').write_text(json.dumps(report, ensure_ascii=False, indent=2)+'\n')


if __name__ == '__main__':
    main()
