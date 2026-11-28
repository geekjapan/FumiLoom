package fumiloom_test

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom"
	"github.com/geekjapan/FumiLoom/archiveinput"
	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/gaiji"
	"github.com/geekjapan/FumiLoom/internal/decode"
	"github.com/geekjapan/FumiLoom/internal/grapheme"
	"github.com/geekjapan/FumiLoom/reader"
	"github.com/geekjapan/FumiLoom/resource"
	"github.com/geekjapan/FumiLoom/writer"
)

// Benchmarks exercise the public stage boundaries, including validation performed by each API.
func BenchmarkProductionStages(b *testing.B) {
	ctx := b.Context()
	prose := strings.Repeat("波止場の灯を読む。\n", 512)
	notes := strings.Repeat("※［＃灯、U+706F］｜岸《きし》\n", 512)
	read := func(format, s string) *document.Document {
		d, _, err := reader.Read(ctx, strings.NewReader(s), format)
		if err != nil {
			b.Fatal(err)
		}
		return d
	}
	bench := func(name string, size int, run func() error) {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(size))
			for b.Loop() {
				if err := run(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	for _, enc := range []string{"utf-8", "shift_jis", "cp932"} {
		input := prose
		if enc != "utf-8" {
			input = strings.Repeat("\x82\xa0", 4096)
		}
		bench("Decoder/"+enc, len(input), func() error {
			_, _, err := decode.Read(ctx, strings.NewReader(input), enc)
			return err
		})
	}
	for _, tc := range []struct{ name, format, input string }{
		{"prose", "aozora", prose}, {"annotations", "aozora", notes},
		{"references", "aozora", strings.Repeat("岸［＃「岸」は太字］", 2048)},
		{"short-nodes", "markdown", strings.Repeat("**灯** と ", 2048)},
		{"nested", "html", strings.Repeat("<blockquote>", 16) + "<p>灯</p>" + strings.Repeat("</blockquote>", 16)},
	} {
		bench("Parser/"+tc.name, len(tc.input), func() error {
			_, _, err := reader.Read(ctx, strings.NewReader(tc.input), tc.format)
			return err
		})
	}
	unicodeText := strings.Repeat("か\u3099葛\U000E0100灯", 512)
	bench("Unicode/clusters", len(unicodeText), func() error {
		count := 0
		for range grapheme.Clusters(unicodeText) {
			count++
		}
		if count != 3*512 {
			return fmt.Errorf("got %d clusters", count)
		}
		return nil
	})
	doc := read("aozora", notes)
	bench("GaijiResolver", len(notes), func() error {
		_, err := gaiji.Resolve(ctx, doc, nil, "")
		return err
	})
	if _, err := gaiji.Resolve(ctx, doc, nil, ""); err != nil {
		b.Fatal(err)
	}
	bench("IRValidator", len(notes), doc.Validate)
	imageDoc := read("aozora", "［＃灯（assets/signal.png）入る］")
	root, err := resource.OpenRoot("testdata/m2")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { root.Close() })
	raw := imageDoc.Resources[0]
	info, err := os.Stat("testdata/m2/assets/signal.png")
	if err != nil {
		b.Fatal(err)
	}
	bench("ResourceResolver", int(info.Size()), func() error {
		imageDoc.Resources[0] = raw
		_, err := resource.Resolve(ctx, imageDoc, root)
		return err
	})
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	part, err := z.CreateHeader(&zip.FileHeader{Name: "book.txt", Method: zip.Store})
	if err != nil {
		b.Fatal(err)
	}
	if _, err = io.WriteString(part, prose); err != nil {
		b.Fatal(err)
	}
	if err = z.Close(); err != nil {
		b.Fatal(err)
	}
	bench("ArchiveReader", archive.Len(), func() error {
		_, err := archiveinput.Read(ctx, bytes.NewReader(archive.Bytes()))
		return err
	})
	transform := func(_ context.Context, d *document.Document) ([]document.Diagnostic, error) {
		d.Metadata.Title = "波止場"
		return nil, nil
	}
	for _, use := range []bool{false, true} {
		opts := fumiloom.Options{From: "plaintext"}
		if use {
			opts.Transforms = []fumiloom.Transform{transform}
		}
		bench(fmt.Sprintf("TransformPipeline/enabled-%t", use), len(prose), func() error {
			_, err := fumiloom.Convert(ctx, strings.NewReader(prose), nil, opts)
			return err
		})
	}
	for _, format := range []string{"epub", "json", "html", "markdown", "txt"} {
		bench("Writer/"+format, len(notes), func() error { return writer.Write(ctx, io.Discard, format, doc) })
	}
}
