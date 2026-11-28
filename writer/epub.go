package writer

import (
	"archive/zip"
	"crypto/sha256"
	"fmt"
	"hash/crc32"
	"strings"

	"github.com/geekjapan/FumiLoom/document"
)

const container = `<?xml version="1.0" encoding="UTF-8"?>
<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0">
<rootfiles><rootfile full-path="EPUB/book.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>
`

func writeEPUB(dst output, m document.Metadata, body []byte) error {
	title, lang := escaped(m.Title), escaped(m.Language)
	modified := m.Modified
	if modified == "" {
		modified = "1980-01-01T00:00:00Z"
	}
	identifier := m.Identifier
	if identifier == "" {
		identifier = fmt.Sprintf("sha256:%x", sha256.Sum256(body))
	}
	var creators strings.Builder
	for _, author := range m.Authors {
		fmt.Fprintf(&creators, "<dc:creator>%s</dc:creator>", escaped(author))
	}
	pkg := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="book-id">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:identifier id="book-id">%s</dc:identifier><dc:title>%s</dc:title><dc:language>%s</dc:language>%s
<meta property="dcterms:modified">%s</meta>
</metadata>
<manifest><item id="body" href="content.xhtml" media-type="application/xhtml+xml"/>
<item id="toc" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/></manifest>
<spine><itemref idref="body"/></spine></package>
`, escaped(identifier), title, lang, creators.String(), modified)
	nav := fmt.Sprintf(`<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" lang="%s" xml:lang="%s">
<head><title>%s</title></head><body>
<nav epub:type="toc"><ol><li><a href="content.xhtml">%s</a></li></ol></nav>
</body></html>
`, lang, lang, title, title)
	archive := zip.NewWriter(dst)
	for _, entry := range []struct {
		name string
		data []byte
	}{
		{"mimetype", []byte("application/epub+zip")},
		{"META-INF/container.xml", []byte(container)},
		{"EPUB/book.opf", []byte(pkg)},
		{"EPUB/nav.xhtml", []byte(nav)},
		{"EPUB/content.xhtml", body},
	} {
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
