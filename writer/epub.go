package writer

import (
	"archive/zip"
	"crypto/sha256"
	"fmt"
	"hash/crc32"
	"strings"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/internal/bookcss"
)

const container = `<?xml version="1.0" encoding="UTF-8"?>
<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0">
<rootfiles><rootfile full-path="EPUB/book.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>
`

func chapterHref(index int) string {
	if index == 0 {
		return "content.xhtml"
	}
	return fmt.Sprintf("chapter-%d.xhtml", index+1)
}

// Resource IDs are validated IR identifiers; source paths never become ZIP paths.
func resourceHref(r document.Resource) string {
	ext := ".png"
	if r.MediaType == "image/jpeg" {
		ext = ".jpg"
	}
	return "images/" + r.ID + ext
}

func navigationList(plan document.Navigation, epub bool, title string) string {
	var list strings.Builder
	list.WriteString("<ol>")
	if len(plan.TOC) == 0 || plan.TOC[0].Block > 0 {
		href := "#book-start"
		if epub {
			href = chapterHref(0)
		}
		fmt.Fprintf(&list, `<li><a href="%s">%s</a></li>`, href, escaped(title))
	}
	var headings func([]document.TOCEntry)
	headings = func(entries []document.TOCEntry) {
		for _, entry := range entries {
			href := "#" + entry.Anchor
			if epub {
				href = chapterHref(entry.Chapter) + href
			}
			fmt.Fprintf(&list, `<li><a href="%s">%s</a>`, href, escaped(entry.Label))
			if len(entry.Children) > 0 {
				list.WriteString("<ol>")
				headings(entry.Children)
				list.WriteString("</ol>")
			}
			list.WriteString("</li>")
		}
	}
	headings(plan.TOC)
	list.WriteString("</ol>")
	return list.String()
}

type epubEntry struct {
	name string
	data []byte
}

func trailingRecto(blocks []document.Block, chapter document.Chapter) int {
	for i := chapter.End - 1; i >= chapter.Start; i-- {
		block := blocks[i]
		if block.Type == "paragraph" && !block.HasVisibleContent() {
			continue
		}
		if block.BreakKind == "recto" {
			return i
		}
		break
	}
	return -1
}

func writeEPUB(dst output, d *document.Document, plan document.Navigation) error {
	m := d.Metadata
	title, lang := escaped(m.Title), escaped(m.Language)
	modified := m.Modified
	if modified == "" {
		modified = "1980-01-01T00:00:00Z"
	}
	var creators, manifest, spine strings.Builder
	for _, author := range m.Authors {
		fmt.Fprintf(&creators, "<dc:creator>%s</dc:creator>", escaped(author))
	}
	entries := []epubEntry{
		{"mimetype", []byte("application/epub+zip")},
		{"META-INF/container.xml", []byte(container)},
		{name: "EPUB/book.opf"},
		{name: "EPUB/nav.xhtml"},
	}
	digest := sha256.New()
	if hasBookLayout(d) && m.Identifier == "" {
		fmt.Fprintf(digest, "%d:%s%d:", len(m.Title), m.Title, len(m.Authors))
		for _, author := range m.Authors {
			fmt.Fprintf(digest, "%d:%s", len(author), author)
		}
	}
	targets := headingTargets(plan, true)
	startsOnRecto := false
	for i, chapter := range plan.Chapters {
		if err := dst.ctx.Err(); err != nil {
			return err
		}
		spreadBoundary := -1
		if i+1 < len(plan.Chapters) {
			spreadBoundary = trailingRecto(d.Blocks, chapter)
		}
		body, err := renderPages(dst.ctx, d, plan, chapter, true, spreadBoundary, targets)
		if err != nil {
			return err
		}
		href := chapterHref(i)
		entries = append(entries, epubEntry{"EPUB/" + href, body})
		digest.Write(body)
		fmt.Fprintf(&manifest, `<item id="body-%d" href="%s" media-type="application/xhtml+xml"/>`, i+1, href)
		properties := ""
		if startsOnRecto {
			properties = ` properties="page-spread-right"`
			if d.WritingMode == "vertical" {
				properties = ` properties="page-spread-left"`
			}
		}
		fmt.Fprintf(&spine, `<itemref idref="body-%d"%s/>`, i+1, properties)
		startsOnRecto = spreadBoundary >= 0
	}
	manifest.WriteString(`<item id="toc" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>`)
	progression := ""
	navCSS := ""
	navClass := ""
	if hasBookLayout(d) {
		progression = ` page-progression-direction="ltr"`
		navClass = ` class="horizontal-tb"`
		if d.WritingMode == "vertical" {
			navClass = ` class="vertical-rl"`
			progression = ` page-progression-direction="rtl"`
		}
		manifest.WriteString(`<item id="css" href="book.css" media-type="text/css"/>`)
		navCSS = `<link rel="stylesheet" href="book.css"/>`
		entries = append(entries, epubEntry{"EPUB/book.css", []byte(bookcss.Publication(advancedStyle(d)))})
		coverID := ""
		for i := range d.Blocks {
			if d.Blocks[i].Role == "cover" {
				coverID = d.Blocks[i].Inlines[0].ResourceID
				break
			}
		}
		for i, r := range d.Resources {
			href := resourceHref(r)
			properties := ""
			if r.ID == coverID {
				properties = ` properties="cover-image"`
			}
			fmt.Fprintf(&manifest, `<item id="image-%d" href="%s" media-type="%s"%s/>`, i+1, href, r.MediaType, properties)
			entries = append(entries, epubEntry{"EPUB/" + href, r.Data})
			digest.Write([]byte(r.SHA256))
		}
	}
	identifier := m.Identifier
	if identifier == "" {
		identifier = fmt.Sprintf("sha256:%x", digest.Sum(nil))
	}
	pkg := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="book-id">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:identifier id="book-id">%s</dc:identifier><dc:title>%s</dc:title><dc:language>%s</dc:language>%s
<meta property="dcterms:modified">%s</meta>
</metadata><manifest>%s</manifest><spine%s>%s</spine></package>
`, escaped(identifier), title, lang, creators.String(), modified, manifest.String(), progression, spine.String())
	nav := fmt.Sprintf(`<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" lang="%s" xml:lang="%s"%s>
<head><title>%s</title>%s</head><body>
<nav epub:type="toc">%s</nav>
</body></html>
`, lang, lang, navClass, title, navCSS, navigationList(plan, true, m.Title))
	entries[2].data = []byte(pkg)
	entries[3].data = []byte(nav)
	archive := zip.NewWriter(dst)
	for _, entry := range entries {
		if err := dst.ctx.Err(); err != nil {
			return err
		}
		size := uint64(len(entry.data))
		// Raw stored entries carry sizes in the local header without extra fields or descriptors.
		file, err := archive.CreateRaw(&zip.FileHeader{
			Name: entry.name, Method: zip.Store,
			//lint:ignore SA1019 CreateRaw writes DOS fields directly. OCF forbids a timestamp extra field on mimetype.
			ModifiedDate:  33, // DOS 1980-01-01
			ReaderVersion: 10, CreatorVersion: 10, CRC32: crc32.ChecksumIEEE(entry.data),
			CompressedSize64: size, UncompressedSize64: size,
		})
		if err != nil {
			return err
		}
		if _, err := file.Write(entry.data); err != nil {
			return err
		}
	}
	return archive.Close()
}
