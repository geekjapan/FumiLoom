package archiveinput

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom/resource"
)

func FuzzCBZ(f *testing.F) {
	picture, err := os.ReadFile("../testdata/m2/assets/signal.png")
	if err != nil {
		f.Fatal(err)
	}
	f.Add("page2.png", picture)
	f.Add("page10.jpg", []byte("thumbnail"))
	f.Fuzz(func(t *testing.T, name string, data []byte) {
		if len(name) > 255 || len(data) > 64<<10 {
			t.Skip()
		}
		entry := member{name: name, data: data}
		if strings.HasSuffix(name, "/") {
			entry.data = nil
		}
		raw := pack(t, entry)
		book, err := Read(t.Context(), bytes.NewReader(raw))
		if err != nil {
			return
		}
		d, rs, err := book.CBZ(t.Context())
		if err != nil {
			return
		}
		if _, err := resource.Resolve(t.Context(), d, rs); err != nil {
			return
		}
		if err := d.Validate(); err != nil {
			t.Fatal(err)
		}
		if len(d.Blocks) != 1 || d.Blocks[0].Source != name || d.Blocks[0].Span.End != len(data) ||
			len(d.Resources) != 1 || !bytes.Equal(d.Resources[0].Data, data) {
			t.Fatal("accepted image does not match its source entry")
		}
	})
}
