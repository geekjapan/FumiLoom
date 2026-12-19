package resource

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"encoding/xml"
	"image/jpeg"
	"io"
	"unicode/utf8"

	"github.com/geekjapan/FumiLoom/internal/contextio"
)

// DecodeConfig has already verified the signature. Check every chunk boundary
// and require the compressed pixel stream to consume all IDAT bytes.
func pngContainer(ctx context.Context, data []byte, width, height int) error {
	var idat bytes.Buffer
	for offset := 8; len(data)-offset >= 12; {
		if err := ctx.Err(); err != nil {
			return err
		}
		chunk := data[offset:]
		size := uint64(binary.BigEndian.Uint32(chunk))
		if size > uint64(len(chunk)-12) {
			return ErrContent
		}
		offset += 12 + int(size)
		switch string(chunk[4:8]) {
		case "IHDR", "PLTE", "tRNS":
		case "IDAT":
			idat.Write(chunk[8 : 8+int(size)])
		case "IEND":
			if size != 0 || offset != len(data) {
				return ErrContent
			}
			// A byte reader prevents zlib read-ahead from hiding a trailer.
			compressed := bytes.NewReader(idat.Bytes())
			z, err := zlib.NewReader(compressed)
			if err != nil {
				return err
			}
			maxRaw := int64(8*width*height + 7*height)
			n, err := io.Copy(io.Discard, io.LimitReader(contextio.Reader(ctx, z), maxRaw+1))
			closeErr := z.Close()
			if err != nil {
				return err
			}
			if closeErr != nil {
				return closeErr
			}
			if n > maxRaw || compressed.Len() != 0 {
				return ErrContent
			}
			return nil
		default:
			return ErrContent
		}
	}
	return ErrContent
}

// DecodeConfig has verified SOI; frame and table payloads are checked by Decode.
func jpegContainer(ctx context.Context, data []byte) error {
	var frame []byte
	var progressive, hasXMP, hasExif bool
	var scans progression
	var tables quantizationTables
	var cuts []int
	for pos := 2; len(data)-pos >= 4; {
		if err := ctx.Err(); err != nil {
			return err
		}
		if data[pos] != 0xff {
			return ErrContent
		}
		marker := data[pos+1]
		size := int(binary.BigEndian.Uint16(data[pos+2:]))
		if size < 2 || size > len(data)-pos-2 {
			return ErrContent
		}
		end := pos + 2 + size
		p := data[pos+4 : end]
		switch marker {
		case 0xe0: // JFIF with no thumbnail
			if pos != 2 || len(p) != 14 || string(p[:5]) != "JFIF\x00" || p[5] != 1 || p[6] > 2 || p[7] > 2 || p[12] != 0 || p[13] != 0 {
				return ErrContent
			}
		case 0xe1:
			if frame != nil {
				return ErrContent
			}
			if tiff, ok := bytes.CutPrefix(p, []byte("Exif\x00\x00")); ok {
				if hasExif || !validExif(tiff) {
					return ErrContent
				}
				hasExif = true
			} else {
				if hasXMP || !standardXMP(p) {
					return ErrContent
				}
				hasXMP = true
			}
		case 0xc0, 0xc2:
			if frame != nil || len(p) < 6 || p[0] != 8 || (p[5] != 1 && p[5] != 3) || len(p) != 6+3*int(p[5]) {
				return ErrContent
			}
			frame, progressive = p, marker == 0xc2
		case 0xdb:
			if len(cuts) != 0 || !tables.add(p) {
				return ErrContent
			}
		case 0xc4, 0xdd: // Huffman tables, restart interval
		case 0xda:
			if frame == nil || len(p) == 0 {
				return ErrContent
			}
			if len(cuts) == 0 && !tables.cover(frame) {
				return ErrContent
			}
			if progressive {
				if len(cuts) >= maxProgressiveScans {
					return ErrLimit
				}
				if !scans.add(frame, p) {
					return ErrContent
				}
			} else if p[0] != frame[5] {
				return ErrContent
			}
			next, err := jpegScanEnd(ctx, data, end)
			if err != nil {
				return err
			}
			cut := next - 1
			if cut > end && data[cut-1] == 0xff {
				cut--
			}
			cuts = append(cuts, cut)
			if data[next+1] == 0xd9 {
				if next+2 != len(data) || progressive && !scans.complete(frame) {
					return ErrContent
				}
				return checkScanEnds(ctx, data, cuts)
			}
			if !progressive {
				return ErrContent
			}
			end = next
		default:
			return ErrContent
		}
		pos = end
	}
	return ErrContent
}

// Check only the packet envelope. The original JPEG, including metadata, is preserved.
func standardXMP(segment []byte) bool {
	packet, ok := bytes.CutPrefix(segment, []byte("http://ns.adobe.com/xap/1.0/\x00"))
	if !ok || !utf8.Valid(packet) {
		return false
	}
	packet = bytes.TrimPrefix(packet, []byte("\uFEFF"))
	decoder := xml.NewDecoder(bytes.NewReader(packet))
	rdf := xml.Name{Space: "http://www.w3.org/1999/02/22-rdf-syntax-ns#", Local: "RDF"}
	meta := xml.Name{Space: "adobe:ns:meta/", Local: "xmpmeta"}
	depth := 0
	var root xml.Name
	foundRDF := false
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return foundRDF && depth == 0
		}
		if err != nil {
			return false
		}
		switch t := token.(type) {
		case xml.StartElement:
			switch {
			case depth == 0:
				if root.Local != "" || (t.Name != meta && t.Name != rdf) {
					return false
				}
				root = t.Name
				foundRDF = root == rdf
			case depth == 1 && root == meta:
				if foundRDF || t.Name != rdf {
					return false
				}
				foundRDF = true
			}
			depth++
		case xml.EndElement:
			depth--
		case xml.Directive:
			return false
		case xml.CharData:
			if (depth == 0 || depth == 1 && root == meta) && len(bytes.TrimSpace(t)) != 0 {
				return false
			}
		}
	}
}

type quantizationTables [4]bool

func (tables *quantizationTables) add(segment []byte) bool {
	if len(segment) == 0 {
		return false
	}
	for len(segment) > 0 {
		id, precision := segment[0]&15, segment[0]>>4
		size := 1 + 64*(1+int(precision))
		if int(id) >= len(tables) || precision > 1 || len(segment) < size {
			return false
		}
		tables[id] = true
		segment = segment[size:]
	}
	return true
}

func (tables quantizationTables) cover(frame []byte) bool {
	for i := 8; i < len(frame); i += 3 {
		if id := frame[i]; int(id) >= len(tables) || !tables[id] {
			return false
		}
	}
	return true
}

func jpegScanEnd(ctx context.Context, data []byte, start int) (int, error) {
	for pos := start; pos < len(data); {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		delta := bytes.IndexByte(data[pos:], 0xff)
		if delta < 0 || pos+delta+1 >= len(data) {
			return 0, ErrContent
		}
		pos += delta
		marker := data[pos+1]
		if marker != 0 && (marker < 0xd0 || marker > 0xd7) {
			if pos == start {
				return 0, ErrContent
			}
			return pos, nil
		}
		pos += 2
	}
	return 0, ErrContent
}

// Go's JPEG decoder ignores surplus bytes after the last MCU of each scan.
// Ending the image one coded byte early must make that scan fail to decode.
func checkScanEnds(ctx context.Context, data []byte, cuts []int) error {
	for _, cut := range cuts {
		short := io.MultiReader(bytes.NewReader(data[:cut]), bytes.NewReader(data[len(data)-2:]))
		if _, err := jpeg.Decode(contextio.Reader(ctx, short)); err == nil {
			return ErrContent
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return nil
}
