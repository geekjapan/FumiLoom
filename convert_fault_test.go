package fumiloom_test

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	f "github.com/geekjapan/FumiLoom"
	"github.com/geekjapan/FumiLoom/format"
)

func TestInterruptedInputPreventsOutput(t *testing.T) {
	for _, in := range format.Readers() {
		t.Run(in.ID, func(t *testing.T) {
			opts := f.Options{From: in.ID, To: "html"}
			if in.ID == "zip" {
				opts.Entry, opts.EntryFormat, opts.Encoding = "book.txt", "plaintext", "utf-8"
			}
			source := io.MultiReader(strings.NewReader("prefix"), iotest.ErrReader(io.ErrUnexpectedEOF))
			var output bytes.Buffer
			_, err := f.Convert(t.Context(), source, &output, opts)
			if !errors.Is(err, io.ErrUnexpectedEOF) || output.Len() != 0 {
				t.Fatalf("interrupted input returned %v and wrote %d bytes", err, output.Len())
			}
		})
	}
}
