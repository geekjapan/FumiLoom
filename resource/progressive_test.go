package resource

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image/jpeg"
	"os"
	"testing"
)

func TestProgressiveJPEG(t *testing.T) {
	for _, name := range []string{"gray.jpg", "color.jpg"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("testdata/" + name)
			if err != nil {
				t.Fatal(err)
			}
			d := doc(name)
			if ds, err := Resolve(t.Context(), d, memory(data)); err != nil || len(ds) != 0 {
				t.Fatal(ds, err)
			}
			r := d.Resources[0]
			if r.Width != 19 || r.Height != 13 || r.MediaType != "image/jpeg" || !bytes.Equal(r.Data, data) || r.SHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) {
				t.Fatal("image or descriptor changed")
			}
			if err := ValidateResolved(t.Context(), d.Resources); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestProgressiveJPEGWithExifAndXMP(t *testing.T) {
	j := singleGrayPixelJPEG(2)
	exif := exifSegment(t, "49492a0008000000000000000000")
	data := parts(j[:2], exif, app1(xmpHeader+xmpPacket), j[2:])
	d := doc("cover.jpg")
	if ds, err := Resolve(t.Context(), d, memory(data)); err != nil || len(ds) != 0 {
		t.Fatal(ds, err)
	}
	if !bytes.Equal(d.Resources[0].Data, data) {
		t.Fatal("progressive JPEG metadata changed")
	}
}

func singleGrayPixelJPEG(scans int) []byte {
	data := []byte{0xff, 0xd8, 0xff, 0xdb, 0, 67, 0}
	data = append(data, bytes.Repeat([]byte{1}, 64)...)
	data = append(data, 0xff, 0xc2, 0, 11, 8, 0, 1, 0, 1, 1, 1, 0x11, 0)
	for _, table := range []byte{0, 0x10} {
		data = append(data, 0xff, 0xc4, 0, 20, table, 1)
		data = append(data, make([]byte, 16)...)
	}
	for i := range scans {
		end := i
		if i == scans-1 {
			end = 63
		}
		data = append(data, 0xff, 0xda, 0, 8, 1, 1, 0, byte(i), byte(end), 0, 0x7f)
	}
	return append(data, 0xff, 0xd9)
}

func TestProgressiveScanLimit(t *testing.T) {
	if ds, err := Resolve(t.Context(), doc("ok.jpg"), memory(singleGrayPixelJPEG(16))); err != nil || len(ds) != 0 {
		t.Fatal(ds, err)
	}
	data := singleGrayPixelJPEG(17)
	if _, err := jpeg.Decode(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	d := doc("large.jpg")
	ds, err := Resolve(t.Context(), d, memory(data))
	if !errors.Is(err, ErrLimit) || len(ds) != 1 || ds[0].Code != "resource-limit" || ds[0].Span != d.Blocks[0].Inlines[0].Span || d.Resources[0].Data != nil {
		t.Fatal(ds, err)
	}
}

func TestInvalidProgressiveJPEG(t *testing.T) {
	data := singleGrayPixelJPEG(3)
	sos := []byte{0xff, 0xda}
	frame := bytes.Index(data, []byte{0xff, 0xc2})
	first := bytes.Index(data, sos)
	last := bytes.LastIndex(data, sos)
	eoi := len(data) - 2
	edit := func(pos int, value byte) []byte {
		b := bytes.Clone(data)
		b[pos] = value
		return b
	}
	for name, input := range map[string][]byte{
		"missing DQT":           parts(data[:2], data[frame:]),
		"DQT between scans":     parts(data[:last], data[2:frame], data[last:]),
		"unknown component":     edit(first+5, 2),
		"invalid table":         edit(first+6, 0x40),
		"mixed DC and AC":       edit(first+8, 1),
		"AC before DC":          parts(data[:first], data[first+11:last], data[first:first+11], data[last:]),
		"duplicate DC":          parts(data[:first], data[first:first+11], data[first:]),
		"overlap":               edit(last+7, 1),
		"missing band":          edit(last+7, 3),
		"invalid band":          edit(last+8, 64),
		"missing refinement":    edit(last+9, 1),
		"unexpected refinement": edit(last+9, 0x10),
		"missing scan":          parts(data[:last], data[eoi:]),
		"empty scan":            parts(data[:last-1], data[last:]),
		"extra scan byte":       parts(data[:last], []byte{0}, data[last:]),
		"truncated":             data[:eoi],
		"trailer":               append(bytes.Clone(data), 0),
	} {
		t.Run(name, func(t *testing.T) {
			d := doc("bad.jpg")
			ds, err := Resolve(t.Context(), d, memory(input))
			if !errors.Is(err, ErrContent) || len(ds) != 1 || ds[0].Code != "resource-content" || ds[0].Span != d.Blocks[0].Inlines[0].Span || d.Resources[0].Data != nil {
				t.Fatal(ds, err)
			}
		})
	}
}
