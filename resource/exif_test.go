package resource

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func exifSegment(t testing.TB, tiff string) []byte {
	t.Helper()
	data, err := hex.DecodeString(tiff)
	if err != nil {
		t.Fatal(err)
	}
	return app1("Exif\x00\x00" + string(data))
}

func TestJPEGExif(t *testing.T) {
	j := sample(t, "jpg")
	empty := exifSegment(t, "49492a0008000000"+"0000"+"00000000")
	xmp := app1(xmpHeader + xmpPacket)
	rotated := exifSegment(t, "4d4d002a00000008"+"0001"+"011200030000000100060000"+"00000000")
	dirs := exifSegment(t, "49492a0008000000"+
		"0200"+"698704000100000026000000"+"258804000100000038000000"+"00000000"+
		"0100"+"05a00400010000004a000000"+"00000000"+
		"0100"+"000001000400000002030000"+"00000000"+
		"0100"+"010002000400000052393800"+"00000000")
	artist := exifSegment(t, "49492a0008000000"+"0100"+"3b010200050000001a000000"+"00000000"+"46756d690000")
	const maxValue = 65535 - 2 - 6 - 26
	maxAPP1 := exifSegment(t, "49492a0008000000"+"0100"+"7c920700ddff00001a000000"+"00000000"+strings.Repeat("01", maxValue))
	for name, segments := range map[string][]byte{
		"empty":                         empty,
		"maximum APP1":                  maxAPP1,
		"big endian rotation":           rotated,
		"external value":                artist,
		"Exif GPS and interoperability": dirs,
		"Exif and XMP":                  parts(empty, xmp),
		"XMP and Exif":                  parts(xmp, rotated),
	} {
		t.Run(name, func(t *testing.T) {
			data := parts(j[:2], segments, j[2:])
			d := doc("art.jpg")
			ds, err := Resolve(t.Context(), d, memory(data))
			if err != nil || len(ds) != 0 {
				t.Fatal(ds, err)
			}
			r := d.Resources[0]
			if !bytes.Equal(r.Data, data) || r.SHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) || r.Width != 19 || r.Height != 12 {
				t.Fatal("image or descriptor changed")
			}
			if err := ValidateResolved(t.Context(), d.Resources); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestJPEGInvalidExif(t *testing.T) {
	j := sample(t, "jpg")
	const header = "49492a0008000000"
	const next = "00000000"
	one := func(entry string) string { return header + "0100" + entry + next }
	empty := exifSegment(t, header+"0000"+next)
	invalid := map[string][]byte{
		"duplicate":         parts(j[:2], empty, empty, j[2:]),
		"short APP1 length": parts(j[:2], empty[:3], []byte{21}, empty[4:], j[2:]),
		"long APP1 length":  parts(j[:2], empty[:3], []byte{23}, empty[4:], j[2:]),
	}
	scan := bytes.Index(j, []byte{0xff, 0xda})
	invalid["late"] = parts(j[:scan], empty, j[scan:])
	for name, tiff := range map[string]string{
		"short header":         "49492a00",
		"byte order":           "494d2a00080000000000" + next,
		"magic":                "49492b00080000000000" + next,
		"IFD overflow":         "49492a00ffffffff0000" + next,
		"odd IFD":              "49492a0009000000000000" + next,
		"missing next":         header + "0000",
		"thumbnail":            header + "00000e0000000000" + next,
		"truncated IFD":        header + "ffff" + next,
		"unused bytes":         header + "0000" + next + "beef",
		"unknown type":         one("3b01ffff0100000000000000"),
		"empty count":          one("3b0102000000000000000000"),
		"count overflow":       one("1a010500000000201a000000"),
		"invalid value offset": one("3b01020005000000ffffffff"),
		"overlapping value":    one("3b0102000500000008000000"),
		"short value":          one("3b010200050000001a000000") + "41424300",
		"missing NUL":          one("3b0102000400000041424344"),
		"orientation zero":     one("120103000100000000000000"),
		"orientation high":     one("120103000100000009000000"),
		"orientation type":     one("120104000100000001000000"),
		"orientation count":    one("120103000200000001000100"),
		"cycle":                one("698704000100000008000000"),
		"GPS past end":         one("25880400010000001a000000"),
		"wrong pointer type":   one("69870300010000001a000000") + "0000" + next,
		"misplaced interop":    one("05a00400010000001a000000") + "0000" + next,
		"thumbnail offset":     one("01020400010000001a000000"),
		"repeated tag":         header + "0200" + "120103000100000001000000" + "120103000100000002000000" + next,
	} {
		invalid[name] = parts(j[:2], exifSegment(t, tiff), j[2:])
	}
	for name, data := range invalid {
		t.Run(name, func(t *testing.T) {
			d := doc("art.jpg")
			ds, err := Resolve(t.Context(), d, memory(data))
			if !errors.Is(err, ErrContent) || len(ds) != 1 || ds[0].Code != "resource-content" || ds[0].Span != d.Blocks[0].Inlines[0].Span || d.Resources[0].Data != nil {
				t.Fatal(ds, err)
			}
		})
	}
}
