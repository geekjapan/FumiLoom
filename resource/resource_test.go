package resource

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"testing/iotest"

	"github.com/geekjapan/FumiLoom/document"
)

type opener func(context.Context, string) (io.ReadCloser, error)

func (f opener) Open(ctx context.Context, path string) (io.ReadCloser, error) { return f(ctx, path) }

func doc(paths ...string) *document.Document {
	d := &document.Document{}
	for i, p := range paths {
		id := document.ResourceID(p)
		d.Resources = append(d.Resources, document.Resource{ID: id, Path: p})
		d.Blocks = append(d.Blocks, document.Block{Inlines: []document.Inline{{Type: "image", Text: "灯", ResourceID: id, Span: document.Span{Start: i*10 + 2, End: i*10 + 9}}}})
	}
	return d
}

func sample(t testing.TB, format string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 19, 12))
	for y := range 12 {
		for x := range 19 {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x * 12), G: uint8(y * 20), B: 42, A: 255})
		}
	}
	var out bytes.Buffer
	var err error
	if format == "png" {
		err = png.Encode(&out, img)
	} else {
		err = jpeg.Encode(&out, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func memory(data []byte) Resolver {
	return opener(func(context.Context, string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil })
}

func TestResolve(t *testing.T) {
	for _, ext := range []string{"png", "jpg", "jpeg"} {
		t.Run(ext, func(t *testing.T) {
			data := sample(t, ext)
			d := doc("pictures/灯." + ext)
			diag, err := Resolve(t.Context(), d, memory(data))
			if err != nil || len(diag) != 0 {
				t.Fatalf("%v %v", diag, err)
			}
			r := d.Resources[0]
			if r.Width != 19 || r.Height != 12 || !bytes.Equal(data, r.Data) || r.SHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) {
				t.Fatalf("bad image descriptor %#v", r)
			}
			if err := ValidateResolved(t.Context(), d.Resources); err != nil {
				t.Fatal(err)
			}
			for _, field := range []string{"hash", "dims", "type", "bytes"} {
				r := d.Resources[0]
				switch field {
				case "hash":
					r.SHA256 = "wrong"
				case "dims":
					r.Height++
				case "type":
					r.MediaType = "text/html"
				case "bytes":
					r.Data = nil
				}
				if !errors.Is(ValidateResolved(t.Context(), []document.Resource{r}), ErrContent) {
					t.Errorf("accepted altered %s", field)
				}
			}
		})
	}
}

func chunk(name string, data []byte) []byte {
	p := make([]byte, 12+len(data))
	binary.BigEndian.PutUint32(p, uint32(len(data)))
	copy(p[4:], name)
	copy(p[8:], data)
	binary.BigEndian.PutUint32(p[len(p)-4:], crc32.ChecksumIEEE(p[4:len(p)-4]))
	return p
}
func parts(xs ...[]byte) []byte { return bytes.Join(xs, nil) }

func TestProfile(t *testing.T) {
	p, j := sample(t, "png"), sample(t, "jpg")
	iend := len(p) - 12
	oversized := bytes.Clone(p)
	binary.BigEndian.PutUint32(oversized[16:20], document.MaxImageDimension+1)
	binary.BigEndian.PutUint32(oversized[29:33], crc32.ChecksumIEEE(oversized[12:29]))
	badCRC := bytes.Clone(p)
	badCRC[len(p)-1] ^= 1
	jfif := []byte{0xff, 0xe0, 0, 16, 'J', 'F', 'I', 'F', 0, 1, 1, 0, 0, 1, 0, 1, 0, 0}
	jfifImage := parts(j[:2], jfif, j[2:])
	if _, err := Resolve(t.Context(), doc("a.jpg"), memory(jfifImage)); err != nil {
		t.Fatalf("valid JFIF: %v", err)
	}
	thumb := bytes.Clone(jfif)
	thumb[len(thumb)-1] = 1
	for _, tc := range []struct {
		name, path string
		data       []byte
		err        error
	}{
		{"png trailer", "a.png", append(bytes.Clone(p), 0), ErrContent},
		{"png metadata", "a.png", parts(p[:iend], chunk("tEXt", []byte("caption")), p[iend:]), ErrContent},
		{"IDAT trailer", "a.png", parts(p[:iend], chunk("IDAT", []byte{1, 2, 3}), p[iend:]), ErrContent},
		{"png checksum", "a.png", badCRC, ErrContent},
		{"png dimensions", "a.png", oversized, ErrLimit},
		{"png truncated", "a.png", p[:len(p)-4], ErrContent},
		{"jpeg trailer", "a.jpg", append(bytes.Clone(j), 0), ErrContent},
		{"jpeg scan trailer", "a.jpg", parts(j[:len(j)-2], []byte{1}, j[len(j)-2:]), ErrContent},
		{"jpeg metadata", "a.jpg", parts(j[:2], []byte{0xff, 0xfe, 0, 3, 'a'}, j[2:]), ErrContent},
		{"jpeg thumbnail", "a.jpg", parts(j[:2], thumb, j[2:]), ErrContent},
		{"jpeg truncated", "a.jpg", j[:len(j)-2], ErrContent},
		{"png as jpeg", "a.jpg", p, ErrContent},
		{"jpeg as png", "a.png", j, ErrContent},
		{"empty", "a.jpg", nil, ErrContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := doc(tc.path)
			diag, err := Resolve(t.Context(), d, memory(tc.data))
			if !errors.Is(err, document.ErrInvalid) || !errors.Is(err, tc.err) || len(diag) != 1 || diag[0].Severity != "error" || diag[0].Span != d.Blocks[0].Inlines[0].Span || d.Resources[0].Data != nil {
				t.Fatalf("%v %v", diag, err)
			}
		})
	}
}

func TestResolverErrors(t *testing.T) {
	ctx := t.Context()
	p := sample(t, "png")
	calls := 0
	resolver := opener(func(ctx context.Context, path string) (io.ReadCloser, error) {
		calls++
		if path == "missing.png" {
			return nil, fs.ErrNotExist
		}
		return io.NopCloser(bytes.NewReader(p)), nil
	})
	d := doc("a.png", "missing.png")
	diag, err := Resolve(ctx, d, resolver)
	if !errors.Is(err, ErrMissing) || len(diag) != 1 || diag[0].Code != "resource-missing" || diag[0].Span.Start != 12 || calls != 2 || d.Resources[0].Data != nil {
		t.Fatalf("%v %v", diag, err)
	}
	for _, p := range []string{"../a.png", "https://domain.example/a.png", "/a.png", "a\\b.png"} {
		if _, err := Resolve(ctx, doc(p), resolver); !errors.Is(err, ErrPath) || calls != 2 {
			t.Errorf("path %q: %v calls=%d", p, err, calls)
		}
	}
	if _, err := Resolve(ctx, doc("a.svg"), resolver); !errors.Is(err, ErrContent) || calls != 2 {
		t.Fatalf("unsupported extension: %v, calls=%d", err, calls)
	}
	if diag, err := Resolve(ctx, doc("a.png"), nil); !errors.Is(err, ErrRoot) || diag[0].Code != "resource-root" {
		t.Fatalf("%v %v", diag, err)
	}
	if _, err := Resolve(ctx, doc(), nil); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := Resolve(ctx, d, resolver); !errors.Is(err, context.Canceled) || calls != 2 {
		t.Fatalf("%v calls=%d", err, calls)
	}
}

func TestNestedReferences(t *testing.T) {
	for _, kind := range []string{"image", "gaiji"} {
		t.Run(kind, func(t *testing.T) {
			d := doc("ok.png", "../outside.png")
			first := d.Blocks[1].Inlines[0]
			first.Type = kind
			if kind == "gaiji" {
				first.Gaiji = &document.Gaiji{Status: "image", Description: "灯"}
			}
			later := first
			later.Span = document.Span{Start: 41, End: 50}
			d.Blocks[1].Inlines = []document.Inline{
				{Type: "warichu", Children: []document.Inline{first}}, later,
			}
			d.Blocks[1] = document.Block{Source: "book/chapter.md", Children: []document.Block{d.Blocks[1]}}
			calls := 0
			data := sample(t, "png")
			r := opener(func(_ context.Context, p string) (io.ReadCloser, error) {
				calls++
				if p != "ok.png" {
					t.Fatalf("opened %q", p)
				}
				return io.NopCloser(bytes.NewReader(data)), nil
			})
			ds, err := Resolve(t.Context(), d, r)
			if !errors.Is(err, ErrPath) || len(ds) != 1 || ds[0].Span != first.Span || ds[0].Source != "book/chapter.md" || calls != 1 || d.Resources[0].Data != nil {
				t.Fatalf("diagnostics=%v error=%v calls=%d", ds, err, calls)
			}
		})
	}
}

func TestImageGaijiSharesIllustration(t *testing.T) {
	d := doc("灯.png")
	illustration := d.Blocks[0].Inlines[0]
	gaiji := document.Inline{
		Type: "gaiji", Gaiji: &document.Gaiji{Status: "image", Description: "灯"},
		ResourceID: illustration.ResourceID, Span: document.Span{Start: 16, End: 35},
	}
	d.Blocks[0].Inlines = append(d.Blocks[0].Inlines, document.Inline{Type: "warichu", Children: []document.Inline{gaiji}})
	data := sample(t, "png")
	calls := 0
	r := opener(func(_ context.Context, _ string) (io.ReadCloser, error) {
		calls++
		return io.NopCloser(bytes.NewReader(data)), nil
	})
	ds, err := Resolve(t.Context(), d, r)
	if err != nil || len(ds) != 0 || calls != 1 || !bytes.Equal(d.Resources[0].Data, data) {
		t.Fatalf("diagnostics=%v error=%v calls=%d", ds, err, calls)
	}
}

func TestReferenceTraversalLimits(t *testing.T) {
	d := doc("a.png")
	leaf := d.Blocks[0].Inlines[0]
	for depth := 1; depth < document.MaxInlineDepth; depth++ {
		d.Blocks[0].Inlines = []document.Inline{{Children: d.Blocks[0].Inlines}}
	}
	ds, err := Resolve(t.Context(), d, nil)
	if !errors.Is(err, ErrRoot) || len(ds) != 1 || ds[0].Span != leaf.Span {
		t.Fatalf("at depth limit: diagnostics=%v error=%v", ds, err)
	}
	d.Blocks[0].Inlines = []document.Inline{{Children: d.Blocks[0].Inlines}}
	if _, err := Resolve(t.Context(), d, nil); !errors.Is(err, ErrLimit) {
		t.Fatalf("past depth limit: %v", err)
	}
	d.Blocks[0].Inlines = []document.Inline{{Children: make([]document.Inline, document.MaxNodes-1)}}
	if _, err := Resolve(t.Context(), d, nil); !errors.Is(err, ErrLimit) {
		t.Fatalf("past node limit: %v", err)
	}
}

func TestLimits(t *testing.T) {
	d := doc("a.png")
	_, err := Resolve(t.Context(), d, memory(make([]byte, document.MaxResourceBytes+1)))
	if !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	d.Resources = make([]document.Resource, document.MaxResources+1)
	if _, err := Resolve(t.Context(), d, nil); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	data := sample(t, "png")
	if _, err := read(t.Context(), memory(data), document.Resource{Path: "a.png"}, len(data)-1); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	if _, err := inspect(t.Context(), doc("a.png").Resources[0], data, 19*12-1); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
}

func TestRoot(t *testing.T) {
	if !localRootSupported {
		t.Skip("local root unsupported")
	}
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.png")
	data := sample(t, "png")
	for _, p := range []string{filepath.Join(dir, "ok.png"), outside} {
		if err := os.WriteFile(p, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "dir.png"), 0700); err != nil {
		t.Fatal(err)
	}
	r, err := OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err = Resolve(t.Context(), doc("ok.png"), r); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"dir.png", "missing.png"} {
		if _, err := Resolve(t.Context(), doc(p), r); err == nil {
			t.Fatalf("accepted %q", p)
		}
	}
	if _, err = OpenRoot(outside); !errors.Is(err, ErrRoot) {
		t.Fatal(err)
	}
}

func TestRootLinkBoundaries(t *testing.T) {
	if !localRootSupported {
		t.Skip("local root unsupported")
	}
	dir, outside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "ok.png"), sample(t, "png"), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for name, target := range map[string]string{"escape.png": filepath.Join(outside, "ok.png"), "images": outside} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			if runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(1314)) {
				t.Skip("symlink privilege unavailable")
			}
			t.Fatal(err)
		}
	}
	for _, p := range []string{"escape.png", "images/ok.png"} {
		diag, err := Resolve(t.Context(), doc(p), root)
		if !errors.Is(err, ErrPath) || len(diag) != 1 || diag[0].Code != "resource-path" {
			t.Fatalf("%s: %v %v", p, diag, err)
		}
	}
}

func TestRootIdentity(t *testing.T) {
	if !localRootSupported {
		t.Skip("local root unsupported")
	}
	parent := t.TempDir()
	dir := filepath.Join(parent, "images")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data := sample(t, "png")
	if err := os.WriteFile(filepath.Join(dir, "light.png"), data, 0600); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := os.Rename(dir, filepath.Join(parent, "moved")); err != nil {
		// An open directory handle may prevent the rename entirely on Windows.
		if runtime.GOOS == "windows" && (errors.Is(err, syscall.Errno(32)) || errors.Is(err, fs.ErrPermission)) {
			if _, err := Resolve(t.Context(), doc("light.png"), root); err != nil {
				t.Fatal(err)
			}
			return
		}
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "light.png"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	d := doc("light.png")
	if _, err := Resolve(t.Context(), d, root); err != nil || !bytes.Equal(d.Resources[0].Data, data) {
		t.Fatalf("replaced root directory: %v", err)
	}
}

func FuzzResource(f *testing.F) {
	f.Add("a.png", sample(f, "png"))
	j := sample(f, "jpg")
	f.Add("a.jpg", j)
	f.Add("xmp.jpg", parts(j[:2], app1(xmpHeader+xmpPacket), j[2:]))
	exif := exifSegment(f, "49492a0008000000000000000000")
	f.Add("exif.jpg", parts(j[:2], exif, j[2:]))
	f.Add("progressive.jpg", singleGrayPixelJPEG(3))
	f.Add("../a.png", []byte("bad"))
	f.Fuzz(func(t *testing.T, p string, data []byte) {
		d := doc(p)
		diag, err := Resolve(t.Context(), d, memory(data))
		if err != nil {
			if len(diag) != 1 || d.Resources[0].Data != nil {
				t.Fatal("inconsistent rejection")
			}
			return
		}
		if err := ValidateResolved(t.Context(), d.Resources); err != nil {
			t.Fatal(err)
		}
	})
}

type testStream struct {
	io.Reader
	closed   bool
	closeErr error
}

func (s *testStream) Close() error {
	s.closed = true
	return s.closeErr
}

func TestResourceStreamLifecycle(t *testing.T) {
	for _, tc := range []struct {
		name     string
		reader   io.Reader
		closeErr error
	}{
		{"read", iotest.ErrReader(io.ErrUnexpectedEOF), nil},
		{"close", bytes.NewReader(sample(t, "png")), fs.ErrPermission},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &testStream{Reader: tc.reader, closeErr: tc.closeErr}
			r := opener(func(context.Context, string) (io.ReadCloser, error) { return s, nil })
			d := doc("a.png")
			diag, err := Resolve(t.Context(), d, r)
			if !s.closed || !errors.Is(err, ErrIO) || errors.Is(err, document.ErrInvalid) || len(diag) != 1 || diag[0].Code != "resource-io" || d.Resources[0].Data != nil {
				t.Fatalf("closed=%v diag=%v err=%v", s.closed, diag, err)
			}
		})
	}
}

func TestSingleScanJPEGDimensions(t *testing.T) {
	for _, size := range []int{1, 7, 8, 15, 16, 17, 31} {
		for _, quality := range []int{1, 75, 100} {
			img := image.NewGray(image.Rect(0, 0, size, size))
			for i := range img.Pix {
				img.Pix[i] = uint8(91 + i*19)
			}
			var b bytes.Buffer
			if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: quality}); err != nil {
				t.Fatal(err)
			}
			if _, err := Resolve(t.Context(), doc("grayscale.jpg"), memory(b.Bytes())); err != nil {
				t.Fatalf("size=%d quality=%d: %v", size, quality, err)
			}
		}
	}
}

func TestEmbeddedAndPersistedImages(t *testing.T) {
	data := sample(t, "png")
	d := doc("image.png")
	d.Resources[0].Data = data
	unexpected := opener(func(context.Context, string) (io.ReadCloser, error) {
		t.Fatal("opened external path for embedded data")
		return nil, ErrIO
	})
	if _, err := Resolve(t.Context(), d, unexpected); err != nil {
		t.Fatal(err)
	}
	saved := d.Resources[0]
	saved.Data = nil
	d.Resources[0] = saved
	if _, err := Resolve(t.Context(), d, memory(data)); err != nil || !bytes.Equal(d.Resources[0].Data, data) {
		t.Fatal("reopen matching resource", err)
	}
	for _, mutate := range []func(*document.Resource){
		func(r *document.Resource) { r.SHA256 = fmt.Sprintf("%064x", 0) },
		func(r *document.Resource) { r.MediaType = "image/jpeg" },
		func(r *document.Resource) { r.Width++ },
		func(r *document.Resource) { r.Height++ },
	} {
		r := saved
		mutate(&r)
		d.Resources[0] = r
		ds, err := Resolve(t.Context(), d, memory(data))
		if !errors.Is(err, ErrContent) || len(ds) != 1 || ds[0].Span != d.Blocks[0].Inlines[0].Span || d.Resources[0].Data != nil {
			t.Fatalf("altered descriptor accepted or overwritten: %v %v", ds, err)
		}
	}
	for _, tc := range []struct {
		data []byte
		err  error
	}{
		{append(bytes.Clone(data), 0), ErrContent},
		{[]byte{}, ErrContent},
		{make([]byte, document.MaxResourceBytes+1), ErrLimit},
	} {
		d = doc("image.png")
		d.Resources[0].Data = tc.data
		if _, err := Resolve(t.Context(), d, unexpected); !errors.Is(err, tc.err) {
			t.Fatal(err)
		}
	}
}

func TestBlockTraversalDepth(t *testing.T) {
	d := doc("image.png")
	d.Source = "chapter/body.html"
	for i := 1; i < document.MaxBlockDepth; i++ {
		d.Blocks = []document.Block{{Children: d.Blocks}}
	}
	ds, err := Resolve(t.Context(), d, nil)
	if !errors.Is(err, ErrRoot) || len(ds) != 1 || ds[0].Source != d.Source {
		t.Fatalf("%v %v", ds, err)
	}
	d.Blocks = []document.Block{{Children: d.Blocks}}
	if _, err := Resolve(t.Context(), d, nil); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
}

const xmpHeader = "http://ns.adobe.com/xap/1.0/\x00"
const xmpPacket = `<?xpacket begin="" id="test"?><x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description rdf:about=""/></rdf:RDF></x:xmpmeta><?xpacket end="w"?>`

func app1(payload string) []byte {
	return parts(binary.BigEndian.AppendUint16([]byte{0xff, 0xe1}, uint16(len(payload)+2)), []byte(payload))
}

func TestJPEGXMP(t *testing.T) {
	j := sample(t, "jpg")
	jfif := []byte{0xff, 0xe0, 0, 16, 'J', 'F', 'I', 'F', 0, 1, 1, 0, 0, 1, 0, 1, 0, 0}
	plain := parts(j[:2], jfif, j[2:])
	marker := app1(xmpHeader + xmpPacket)
	at := 2 + len(jfif)
	with := parts(plain[:at], marker, plain[at:])
	clean := parts(with[:at], with[at+len(marker):])
	if !bytes.Equal(plain, clean) {
		t.Fatal("removing XMP changed the JPEG")
	}
	for name, data := range map[string][]byte{"plain": plain, "xmp": with, "clean": clean, "no-jfif": parts(j[:2], marker, j[2:])} {
		t.Run(name, func(t *testing.T) {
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
	scan := bytes.Index(j, []byte{0xff, 0xda})
	if scan < 0 {
		t.Fatal("missing JPEG scan")
	}
	if _, err := Resolve(t.Context(), doc("late.jpg"), memory(parts(j[:scan], marker, j[scan:]))); !errors.Is(err, ErrContent) {
		t.Fatalf("XMP after frame: %v", err)
	}
	for name, seg := range map[string][]byte{
		"no RDF":        app1(xmpHeader + `<x:xmpmeta xmlns:x="adobe:ns:meta/"/>`),
		"invalid UTF-8": app1(xmpHeader + xmpPacket + "\xff"),
		"exif":          app1("Exif\x00\x00" + xmpPacket),
		"extended":      app1("http://ns.adobe.com/xmp/extension/\x00" + xmpPacket),
		"duplicate":     parts(marker, marker),
		"empty":         app1(xmpHeader),
		"no terminator": app1(xmpHeader[:len(xmpHeader)-1] + xmpPacket),
		"binary":        app1(xmpHeader + xmpPacket + "\x00"),
		"other XML":     app1(xmpHeader + "<doc/>"),
		"DTD":           app1(xmpHeader + "<!DOCTYPE doc>" + xmpPacket),
		"two roots":     app1(xmpHeader + xmpPacket + xmpPacket),
		"broken XML":    app1(xmpHeader + "<x:xmpmeta>"),
		"truncated":     []byte{0xff, 0xe1, 0xff, 0xff},
	} {
		t.Run(name, func(t *testing.T) {
			d := doc("art.jpg")
			ds, err := Resolve(t.Context(), d, memory(parts(j[:2], seg, j[2:])))
			if !errors.Is(err, ErrContent) || len(ds) != 1 || ds[0].Code != "resource-content" || ds[0].Span != d.Blocks[0].Inlines[0].Span || d.Resources[0].Data != nil {
				t.Fatal(ds, err)
			}
		})
	}
}
