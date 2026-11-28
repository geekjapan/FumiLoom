package resource

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"github.com/geekjapan/FumiLoom/internal/contextio"
	"image/jpeg"
	"io"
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

// The supported JPEG profile has one baseline frame and one scan.
// DecodeConfig has verified SOI; frame and table payloads are checked by Decode.
func jpegContainer(ctx context.Context, data []byte) error {
	frameComponents := 0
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
		switch marker {
		case 0xe0: // JFIF with no thumbnail
			p := data[pos+4 : end]
			if pos != 2 || len(p) != 14 || string(p[:5]) != "JFIF\x00" || p[5] != 1 || p[6] > 2 || p[7] > 2 || p[12] != 0 || p[13] != 0 {
				return ErrContent
			}
		case 0xc0:
			if frameComponents != 0 || size < 8 {
				return ErrContent
			}
			frameComponents = int(data[pos+9])
			if frameComponents != 1 && frameComponents != 3 {
				return ErrContent
			}
		case 0xc4, 0xdb, 0xdd: // Huffman tables, quantization tables, restart interval
		case 0xda:
			if frameComponents == 0 || size < 3 || int(data[pos+4]) != frameComponents {
				return ErrContent
			}
			return jpegScan(ctx, data, end)
		default:
			return ErrContent
		}
		pos = end
	}
	return ErrContent
}

func jpegScan(ctx context.Context, data []byte, start int) error {
	for pos := start; pos < len(data); {
		if err := ctx.Err(); err != nil {
			return err
		}
		delta := bytes.IndexByte(data[pos:], 0xff)
		if delta < 0 {
			return ErrContent
		}
		pos += delta
		if pos+1 >= len(data) {
			return ErrContent
		}
		marker := data[pos+1]
		switch {
		case marker == 0 || (marker >= 0xd0 && marker <= 0xd7):
			pos += 2
		case marker == 0xd9:
			if pos+2 != len(data) || pos == start {
				return ErrContent
			}
			// The standard decoder tolerates ignored bytes after the final MCU.
			// A valid single scan requires its last coded byte to decode fully.
			cut := pos - 1
			if cut > start && data[cut-1] == 0xff {
				cut--
			}
			short := io.MultiReader(bytes.NewReader(data[:cut]), bytes.NewReader(data[pos:]))
			if _, err := jpeg.Decode(contextio.Reader(ctx, short)); err == nil {
				return ErrContent
			}
			return ctx.Err()
		default:
			return ErrContent
		}
	}
	return ErrContent
}
