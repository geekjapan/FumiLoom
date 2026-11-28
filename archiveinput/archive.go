// Package archiveinput opens bounded offline manuscript and comic archives in memory.
package archiveinput

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/internal/grapheme"
	"github.com/geekjapan/FumiLoom/resource"
)

const (
	maxEntries  = 256
	maxArchive  = 48 << 20
	maxExpanded = document.MaxBytes + document.MaxTotalResourceBytes
	maxRatio    = 200
)

type Archive struct{ files map[string][]byte }

func invalid(reason string) error { return fmt.Errorf("%w: archive %s", document.ErrInvalid, reason) }

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

// directory checks the physical record count before archive/zip allocates its index.
// Only single-disk, classic ZIP with an exact end record is supported.
func directory(data []byte) ([]int, int, error) {
	le := binary.LittleEndian
	end := bytes.LastIndex(data[max(0, len(data)-65557):], []byte("PK\x05\x06"))
	if end < 0 {
		return nil, 0, invalid("end record")
	}
	end += max(0, len(data)-65557)
	record := data[end:]
	if len(record) < 22 || int(le.Uint16(record[20:])) != len(record)-22 || le.Uint32(record[4:]) != 0 || le.Uint16(record[8:]) != le.Uint16(record[10:]) {
		return nil, 0, invalid("end record")
	}
	count := int(le.Uint16(record[10:]))
	start := uint64(le.Uint32(record[16:]))
	if count == 0 || count > maxEntries || start+uint64(le.Uint32(record[12:])) != uint64(end) {
		return nil, 0, invalid("directory limit or extent")
	}
	offsets := make([]int, 0, count)
	for pos := int(start); pos < end; {
		h := data[pos:end]
		if len(offsets) >= count || len(h) < 46 || string(h[:4]) != "PK\x01\x02" || le.Uint16(h[34:]) != 0 {
			return nil, 0, invalid("directory record")
		}
		size := 46 + int(le.Uint16(h[28:])) + int(le.Uint16(h[30:])) + int(le.Uint16(h[32:]))
		local := uint64(le.Uint32(h[42:]))
		if size > len(h) || local >= start {
			return nil, 0, invalid("directory extent")
		}
		offsets = append(offsets, int(local))
		pos += size
	}
	if len(offsets) != count {
		return nil, 0, invalid("directory count")
	}
	return offsets, int(start), nil
}

func foldRune(r rune) rune {
	minimum := r
	for c := unicode.SimpleFold(r); c != r; c = unicode.SimpleFold(c) {
		minimum = min(minimum, c)
	}
	return minimum
}

type pathRecord struct {
	name          string
	dir, explicit bool
	children      map[string]*pathRecord
}

func checkName(root *pathRecord, name string, dir bool) error {
	if err := document.ValidateResourcePath(name); err != nil {
		return err
	}
	if !grapheme.SafeNFCName(name) {
		return invalid("entry name normalization")
	}
	parent := root
	for {
		part, rest, more := strings.Cut(name, "/")
		key := strings.Map(foldRune, part)
		isDir := more || dir
		if parent.children == nil {
			parent.children = map[string]*pathRecord{}
		}
		node := parent.children[key]
		if node == nil {
			node = &pathRecord{name: part, dir: isDir}
			parent.children[key] = node
		}
		if node.name != part || node.dir != isDir || !more && node.explicit {
			return invalid("name collision")
		}
		if !more {
			node.explicit = true
			return nil
		}
		parent, name = node, rest
	}
}

func checkHeader(h []byte, f *zip.File) ([]byte, error) {
	le := binary.LittleEndian
	if len(h) < 30 || string(h[:4]) != "PK\x03\x04" || le.Uint16(h[6:]) != f.Flags || le.Uint16(h[8:]) != f.Method {
		return nil, invalid("local header")
	}
	nameEnd := 30 + int(le.Uint16(h[26:]))
	dataStart := nameEnd + int(le.Uint16(h[28:]))
	if dataStart > len(h) || string(h[30:nameEnd]) != f.Name || f.CompressedSize64 > uint64(len(h)-dataStart) {
		return nil, invalid("local entry extent")
	}
	if f.Flags&8 == 0 && (le.Uint32(h[14:]) != f.CRC32 || uint64(le.Uint32(h[18:])) != f.CompressedSize64 || uint64(le.Uint32(h[22:])) != f.UncompressedSize64) {
		return nil, invalid("local size or checksum")
	}
	allowed := uint16(0x808) // data descriptor and UTF-8
	if f.Method == zip.Deflate {
		allowed |= 6
	} else if f.Method != zip.Store {
		return nil, invalid("compression method")
	}
	if f.Flags & ^allowed != 0 || f.NonUTF8 {
		return nil, invalid("entry flags or encoding")
	}
	if f.CreatorVersion>>8 == 3 || f.CreatorVersion>>8 == 19 {
		kind := f.ExternalAttrs >> 28
		if kind != 0 && !(kind == 4 && strings.HasSuffix(f.Name, "/")) && !(kind == 8 && !strings.HasSuffix(f.Name, "/")) {
			return nil, invalid("entry type")
		}
	} else if f.ExternalAttrs&(8|0x40|0x400) != 0 {
		return nil, invalid("special file attribute")
	}
	end := dataStart + int(f.CompressedSize64)
	rest := h[end:]
	if f.Flags&8 != 0 {
		if len(rest) == 16 && string(rest[:4]) == "PK\x07\x08" {
			rest = rest[4:]
		}
		if len(rest) != 12 || le.Uint32(rest) != f.CRC32 || uint64(le.Uint32(rest[4:])) != f.CompressedSize64 || uint64(le.Uint32(rest[8:])) != f.UncompressedSize64 {
			return nil, invalid("data descriptor")
		}
	} else if len(rest) != 0 {
		return nil, invalid("local extent")
	}
	return h[dataStart:end], nil
}

type byteBudget struct{ compressed, expanded uint64 }

func (b *byteBudget) consume(compressed, expanded uint64) bool {
	if compressed > b.compressed || expanded > b.expanded || expanded > document.MaxBytes || expanded > maxRatio*compressed {
		return false
	}
	b.compressed -= compressed
	b.expanded -= expanded
	return true
}

// Read checks all members, including unselected files, before granting access.
func Read(ctx context.Context, r io.Reader) (*Archive, error) {
	if r == nil {
		return nil, invalid("missing reader")
	}
	data, err := io.ReadAll(io.LimitReader(contextReader{ctx, r}, maxArchive+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxArchive {
		return nil, invalid("input byte limit")
	}
	offsets, central, err := directory(data)
	if err != nil {
		return nil, err
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) != len(offsets) {
		return nil, invalid("ZIP index")
	}
	ordered := slices.Clone(offsets)
	slices.Sort(ordered)
	if ordered[0] != 0 {
		return nil, invalid("prefix")
	}
	ends := map[int]int{}
	for i, offset := range ordered {
		end := central
		if i+1 < len(ordered) {
			end = ordered[i+1]
		}
		if offset == end {
			return nil, invalid("overlapping entries")
		}
		ends[offset] = end
	}
	names := &pathRecord{}
	a := &Archive{files: map[string][]byte{}}
	budget := byteBudget{compressed: maxArchive, expanded: maxExpanded}
	for i, f := range z.File {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		packed, err := checkHeader(data[offsets[i]:ends[offsets[i]]], f)
		if err != nil {
			return nil, err
		}
		dir := strings.HasSuffix(f.Name, "/")
		if dir && (f.Mode().Type() != fs.ModeDir || f.UncompressedSize64 != 0 || f.CRC32 != 0) || !dir && !f.Mode().IsRegular() {
			return nil, invalid("entry type")
		}
		name := strings.TrimSuffix(f.Name, "/")
		if err := checkName(names, name, dir); err != nil {
			return nil, err
		}
		if !budget.consume(f.CompressedSize64, f.UncompressedSize64) {
			return nil, invalid("entry byte or ratio limit")
		}
		raw := bytes.NewReader(packed)
		stream := io.NopCloser(raw)
		if f.Method == zip.Deflate {
			stream = flate.NewReader(raw)
		}
		body, err := io.ReadAll(io.LimitReader(contextReader{ctx, stream}, int64(f.UncompressedSize64)+1))
		closeErr := stream.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil || closeErr != nil || raw.Len() != 0 || uint64(len(body)) != f.UncompressedSize64 || crc32.ChecksumIEEE(body) != f.CRC32 {
			return nil, invalid("entry size or checksum")
		}
		if dir {
			continue
		}
		switch strings.ToLower(path.Ext(name)) {
		case ".zip", ".cbz", ".epub":
			return nil, invalid("nested archive")
		}
		if bytes.HasPrefix(body, []byte("PK\x03\x04")) || bytes.HasPrefix(body, []byte("PK\x05\x06")) {
			return nil, invalid("nested archive")
		}
		a.files[name] = body
	}
	return a, nil
}

type resolver struct {
	a    *Archive
	base string
}

func (rs resolver) Open(ctx context.Context, name string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := document.ValidateResourcePath(name); err != nil {
		return nil, resource.ErrPath
	}
	data, ok := rs.a.files[path.Join(rs.base, name)]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

// Manuscript selects an exact member and confines all asset lookups to its directory.
func (a *Archive) Manuscript(ctx context.Context, entry string) (io.Reader, resource.Resolver, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := document.ValidateResourcePath(entry); err != nil {
		return nil, nil, err
	}
	if a == nil {
		return nil, nil, invalid("missing archive")
	}
	data, ok := a.files[entry]
	if !ok {
		return nil, nil, invalid("manuscript missing")
	}
	return bytes.NewReader(data), resolver{a, path.Dir(entry)}, nil
}
