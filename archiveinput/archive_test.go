package archiveinput

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/resource"
)

type member struct {
	name   string
	data   []byte
	mode   fs.FileMode
	method uint16
}

func pack(t testing.TB, entries ...member) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, e := range entries {
		h := zip.FileHeader{Name: e.name, Method: e.method}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		f, err := w.CreateHeader(&h)
		if err != nil {
			t.Fatal(err)
		}
		if len(e.data) != 0 {
			if _, err = f.Write(e.data); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestManuscript(t *testing.T) {
	data := pack(t, member{name: "棚/原稿.md", data: []byte("book"), method: zip.Deflate}, member{name: "棚/絵.png", data: []byte("inner")}, member{name: "絵.png", data: []byte("outer")}, member{name: "棚/"})
	a, err := Read(t.Context(), bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	r, resources, err := a.Manuscript(t.Context(), "棚/原稿.md")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(r)
	if string(body) != "book" || err != nil {
		t.Fatal(string(body), err)
	}
	image, err := resources.Open(t.Context(), "絵.png")
	if err != nil {
		t.Fatal(err)
	}
	defer image.Close()
	body, err = io.ReadAll(image)
	if string(body) != "inner" || err != nil {
		t.Fatal(string(body), err)
	}
	if _, err := resources.Open(t.Context(), "../絵.png"); !errors.Is(err, resource.ErrPath) {
		t.Fatal(err)
	}
	if _, err := resources.Open(t.Context(), "absent.png"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if _, _, err := a.Manuscript(t.Context(), ""); err == nil {
		t.Fatal("selected empty name")
	}
}

func TestCBZ(t *testing.T) {
	image, err := os.ReadFile("../testdata/m2/assets/signal.png")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"巻2/a2.png", "巻2/a02.png", "巻2/a10.png", "巻10/a1.png"}
	data := pack(t, member{name: want[3], data: image}, member{name: want[1], data: image}, member{name: want[2], data: image}, member{name: want[0], data: image})
	a, err := Read(t.Context(), bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	d, res, err := a.CBZ(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Blocks) != 2*len(want)-1 {
		t.Fatal(d.Blocks)
	}
	for i, name := range want {
		b := d.Blocks[2*i]
		if b.Source != name || b.Span != (document.Span{End: len(image)}) || b.Inlines[0].ResourceID != document.ResourceID(name) {
			t.Fatal(b)
		}
		if i > 0 {
			boundary := d.Blocks[2*i-1]
			if boundary.Type != "boundary" || boundary.BreakKind != "page" || boundary.Source != name || boundary.Span != (document.Span{}) {
				t.Fatal(boundary)
			}
		}
	}
	if _, err := resource.Resolve(t.Context(), d, res); err != nil {
		t.Fatal(err)
	}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, e := range []member{{name: "ComicInfo.xml"}, {name: "page.jpg"}, {name: "images/"}} {
		a, err := Read(t.Context(), bytes.NewReader(pack(t, e)))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := a.CBZ(t.Context()); !errors.Is(err, document.ErrInvalid) {
			t.Fatal(err)
		}
	}
}

func TestArchiveRefusals(t *testing.T) {
	bad := [][]member{
		{{name: "same"}, {name: "same"}}, {{name: "K/a"}, {name: "K/b"}}, {{name: "a/b"}, {name: "a"}}, {{name: "A"}, {name: "a/b"}}, {{name: "a/", mode: fs.ModeSymlink | 0777}},
		{{name: "link", mode: fs.ModeSymlink | 0777}}, {{name: "pipe", mode: fs.ModeNamedPipe | 0600}}, {{name: "nested.CbZ"}}, {{name: "book.txt", data: []byte("PK\x03\x04")}},
		{{name: "x", data: bytes.Repeat([]byte("x"), 64<<10), method: zip.Deflate}},
	}
	for _, p := range []string{"", "../a", "/a", "a//b", "a/./b", `c:\a`, `a\b`, "NUL.txt", "NUL .x", "COM¹.jpg", "x:stream", "a. ", "a.", "a\x00b", "a/%2e", "https://host"} {
		bad = append(bad, []member{{name: p}})
	}
	many := make([]member, maxEntries+1)
	for i := range many {
		many[i].name = fmt.Sprint(i)
	}
	bad = append(bad, many)
	for _, entries := range bad {
		if _, err := Read(t.Context(), bytes.NewReader(pack(t, entries...))); !errors.Is(err, document.ErrInvalid) {
			t.Errorf("%q: %v", entries[0].name, err)
		}
	}
}

func TestArchiveIntegrity(t *testing.T) {
	base := pack(t, member{name: "book.txt", data: []byte("checked text")}, member{name: "unused", data: []byte("also checked")})
	for _, damage := range []func([]byte){
		func(b []byte) { b[bytes.Index(b, []byte("also checked"))] ^= 1 },
		func(b []byte) { b[6] |= 1 },
		func(b []byte) { b[6] |= 1; b[bytes.Index(b, []byte("PK\x01\x02"))+8] |= 1 },
		func(b []byte) { b[30] = 'z' },
		func(b []byte) {
			c := bytes.Index(b, []byte("PK\x01\x02"))
			binary.LittleEndian.PutUint32(b[c+24:], document.MaxBytes+1)
		},
		func(b []byte) { c := bytes.Index(b, []byte("PK\x01\x02")); binary.LittleEndian.PutUint32(b[c+24:], 1) },
		func(b []byte) { c := bytes.Index(b, []byte("PK\x01\x02")); binary.LittleEndian.PutUint32(b[c+16:], 0) },
		func(b []byte) { e := bytes.LastIndex(b, []byte("PK\x05\x06")); b[e+8] = 1; b[e+10] = 1 },
	} {
		b := bytes.Clone(base)
		damage(b)
		if _, err := Read(t.Context(), bytes.NewReader(b)); !errors.Is(err, document.ErrInvalid) {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Read(ctx, bytes.NewReader(base)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func FuzzRead(f *testing.F) {
	f.Add(pack(f, member{name: "dir/book.txt", data: []byte("原稿"), method: zip.Deflate}))
	f.Add([]byte("ZIP"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 1<<20 {
			t.Skip()
		}
		a, err := Read(t.Context(), bytes.NewReader(b))
		if err != nil {
			return
		}
		for p := range a.files {
			if document.ValidateResourcePath(p) != nil || strings.HasSuffix(p, "/") {
				t.Fatal(p)
			}
		}
	})
}

func TestByteBudget(t *testing.T) {
	for _, limit := range []struct {
		b                    byteBudget
		compressed, expanded uint64
	}{
		{byteBudget{maxArchive, maxExpanded}, maxArchive + 1, 1},
		{byteBudget{maxArchive, maxExpanded}, document.MaxBytes, document.MaxBytes + 1},
		{byteBudget{100, 100}, 1, 101},
		{byteBudget{100, 1000}, 1, maxRatio + 1},
		{byteBudget{100, 1000}, 0, 1},
	} {
		b := limit.b
		if b.consume(limit.compressed, limit.expanded) || b != limit.b {
			t.Fatal(limit)
		}
	}
	b := byteBudget{maxArchive, maxExpanded}
	for range maxExpanded / document.MaxBytes {
		if !b.consume(document.MaxBytes, document.MaxBytes) {
			t.Fatal(b)
		}
	}
	if b.expanded != 0 || b.consume(1, 1) {
		t.Fatal(b)
	}
	b = byteBudget{1, maxRatio}
	if !b.consume(1, maxRatio) || b != (byteBudget{}) {
		t.Fatal(b)
	}
}

func TestStoredWithoutDescriptor(t *testing.T) {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	h := zip.FileHeader{Name: "data", Method: zip.Store, UncompressedSize64: 1, CompressedSize64: 1, CRC32: 0}
	entry, err := w.CreateRaw(&h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = entry.Write([]byte{'x'}); err != nil {
		t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = Read(t.Context(), bytes.NewReader(b.Bytes())); !errors.Is(err, document.ErrInvalid) {
		t.Fatal("zero CRC accepted", err)
	}
}

func TestUnicodeEntryNames(t *testing.T) {
	for _, name := range []string{"棚/が-é-각.png", "葛\U000E0100.jpg", "marks/q\u0315.txt"} {
		const body = "か\u3099e\u0301\u1100\u1161"
		a, err := Read(t.Context(), bytes.NewReader(pack(t, member{name: name, data: []byte(body)})))
		if err != nil || string(a.files[name]) != body {
			t.Fatalf("%q: %v", name, err)
		}
	}
	for _, names := range [][]string{
		{"棚/が.png", "棚/か\u3099.png"}, {"é", "e\u0301"}, {"Å", "\u212b"},
		{"가", "\u1100\u1161"}, {"각", "가\u11a8"}, {"\u0315\u0316", "\u0316\u0315"},
		{"\u212b"}, {"\u1161"}, {"\u0315\u0316"},
	} {
		var entries []member
		for _, name := range names {
			entries = append(entries, member{name: name})
		}
		if _, err := Read(t.Context(), bytes.NewReader(pack(t, entries...))); !errors.Is(err, document.ErrInvalid) {
			t.Errorf("%q: %v", names, err)
		}
	}
}
