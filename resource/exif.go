package resource

import "encoding/binary"

func validExif(tiff []byte) bool {
	if len(tiff) < 8 {
		return false
	}
	var order binary.ByteOrder
	switch string(tiff[:4]) {
	case "II\x2a\x00":
		order = binary.LittleEndian
	case "MM\x00\x2a":
		order = binary.BigEndian
	default:
		return false
	}

	used := make([]bool, len(tiff))
	claim := func(start, size uint64) []byte {
		end := start + size
		if start < 8 || start%2 != 0 || end > uint64(len(tiff)) {
			return nil
		}
		for i := start; i < end; i++ {
			if used[i] {
				return nil
			}
			used[i] = true
		}
		return tiff[start:end]
	}

	const (
		orientation = 0x0112
		exif        = 0x8769
		gps         = 0x8825
		interop     = 0xa005
	)
	parent := map[uint16]uint16{exif: 0, gps: 0, interop: exif}
	width := [...]uint64{1: 1, 2: 1, 3: 2, 4: 4, 5: 8, 7: 1, 9: 4, 10: 8}
	type directory struct {
		kind   uint16
		offset uint32
	}
	dirs := []directory{{offset: order.Uint32(tiff[4:])}}
	for i := 0; i < len(dirs); i++ {
		dir := dirs[i]
		offset := uint64(dir.offset)
		if offset+2 > uint64(len(tiff)) {
			return false
		}
		n := uint64(order.Uint16(tiff[offset:]))
		ifd := claim(offset, 2+12*n+4)
		if ifd == nil || order.Uint32(ifd[len(ifd)-4:]) != 0 {
			return false
		}
		var previous uint16
		for j := range n {
			entry := ifd[2+12*j:]
			tag, typ := order.Uint16(entry), order.Uint16(entry[2:])
			count := order.Uint32(entry[4:])
			if (j != 0 && tag <= previous) || int(typ) >= len(width) || width[typ] == 0 || count == 0 {
				return false
			}
			previous = tag
			size := uint64(count) * width[typ]
			value := entry[8:12]
			if size > 4 {
				value = claim(uint64(order.Uint32(value)), size)
				if value == nil {
					return false
				}
			}
			if typ == 2 && value[size-1] != 0 {
				return false
			}
			switch tag {
			case orientation:
				code := order.Uint16(value)
				if dir.kind != 0 || typ != 3 || count != 1 || code < 1 || code > 8 {
					return false
				}
			case 0x0111, 0x0117, 0x0201, 0x0202:
				return false
			default:
				parentKind, pointer := parent[tag]
				if !pointer {
					continue
				}
				if dir.kind != parentKind || typ != 4 || count != 1 {
					return false
				}
				dirs = append(dirs, directory{tag, order.Uint32(value)})
			}
		}
	}
	for i := 8; i < len(tiff); i++ {
		if !used[i] && tiff[i] != 0 {
			return false
		}
	}
	return true
}
