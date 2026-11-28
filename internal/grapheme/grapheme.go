// Package grapheme segments decoded UTF-8 and classifies ideographic variation
// sequences without changing the input. Data provenance is in docs/UNICODE.md.
package grapheme

import (
	_ "embed"
	"encoding/binary"
	"iter"
	"sort"
)

//go:embed properties.bin
var properties []byte

//go:embed han.bin
var han []byte

//go:embed nfc-name.bin
var nfcName []byte

//go:embed ivs.bin
var ivs []byte

const (
	other = iota
	cr
	lf
	control
	l
	v
	t
	lv
	lvt
	extend
	zwj
	spacingMark
	prepend
	regional
)

const (
	pictographic    = 16
	consonant       = 1 << 5
	indicExtend     = 2 << 5
	linker          = 3 << 5
	ideographicBase = 128
)

// IsIdeograph reports membership of Unicode 17's Han script for annotations.
func IsIdeograph(r rune) bool {
	i := sort.Search(len(han)/8, func(i int) bool {
		return binary.BigEndian.Uint32(han[8*i+4:]) >= uint32(r)
	})
	return i < len(han)/8 && binary.BigEndian.Uint32(han[8*i:]) <= uint32(r)
}

// SafeNFCName accepts NFC quick-check Yes with no adjacent general-category
// marks. This conservative order check avoids rewriting portable filenames.
func SafeNFCName(s string) bool {
	previousMark := false
	for _, r := range s {
		if r < 128 {
			previousMark = false
			continue
		}
		i := sort.Search(len(nfcName)/5, func(i int) bool { return binary.BigEndian.Uint32(nfcName[5*i:]) >= uint32(r) })
		class := nfcName[5*i+4]
		if class == 2 || (class == 1 && previousMark) {
			return false
		}
		previousMark = class == 1
	}
	return true
}

func property(r rune) byte {
	if r < 128 {
		switch {
		case r == '\r':
			return cr
		case r == '\n':
			return lf
		case r < ' ' || r == 127:
			return control
		default:
			return other
		}
	}
	i := sort.Search(len(properties)/5, func(i int) bool {
		return binary.BigEndian.Uint32(properties[5*i:]) >= uint32(r)
	})
	return properties[5*i+4]
}

type context struct {
	prev                        byte
	oddRegional                 bool
	emojiPrefix, emojiZWJ       bool
	indicConsonant, indicLinked bool
}

func (c context) joins(p byte) bool {
	a, b := c.prev, p&15
	switch {
	case a == cr && b == lf: // GB3
		return true
	case (cr <= a && a <= control) || (cr <= b && b <= control): // GB4–5
		return false
	case a == l && (b == l || b == v || b == lv || b == lvt): // GB6
		return true
	case (a == lv || a == v) && (b == v || b == t): // GB7
		return true
	case (a == lvt || a == t) && b == t: // GB8
		return true
	case b == extend || b == zwj || b == spacingMark || a == prepend: // GB9–9b
		return true
	case c.indicLinked && p&linker == consonant: // GB9c
		return true
	case c.emojiZWJ && p&pictographic != 0: // GB11
		return true
	default:
		return b == regional && c.oddRegional // GB12–13, GB999
	}
}

func (c *context) advance(p byte) {
	c.prev = p & 15
	c.oddRegional = c.prev == regional && !c.oddRegional
	c.emojiZWJ = c.prev == zwj && c.emojiPrefix
	c.emojiPrefix = p&pictographic != 0 || (c.prev == extend && c.emojiPrefix)
	switch p & linker {
	case consonant:
		c.indicConsonant, c.indicLinked = true, false
	case linker:
		c.indicLinked = c.indicConsonant
	case indicExtend:
		// Preserve consonant/linker history through InCB=Extend.
	default:
		c.indicConsonant, c.indicLinked = false, false
	}
}

// Clusters yields byte intervals [start,end) of default extended grapheme clusters.
func Clusters(s string) iter.Seq2[int, int] {
	return func(yield func(int, int) bool) {
		var c context
		start := 0
		for i, r := range s {
			p := property(r)
			if i > 0 && !c.joins(p) {
				if !yield(start, i) {
					return
				}
				start = i
			}
			c.advance(p)
		}
		if start < len(s) {
			yield(start, len(s))
		}
	}
}

const (
	Registered   = "registered"
	Unregistered = "unregistered"
	Misplaced    = "misplaced"
)

type Variation struct {
	Start, End int
	Status     string
}

// Variations yields eligible base-selector pairs and misplaced supplementary
// selectors. Offsets delimit the original UTF-8 substring in either case.
func Variations(s string) iter.Seq[Variation] {
	return func(yield func(Variation) bool) {
		var prev rune
		var prevOffset int
		for i, r := range s {
			if r >= 0xE0100 && r <= 0xE01EF {
				item := Variation{Start: i, End: i + 4, Status: Misplaced}
				if property(prev)&ideographicBase != 0 {
					item.Start = prevOffset
					item.Status = Unregistered
					key := uint32(prev)<<8 | uint32(r-0xE0100)
					n := sort.Search(len(ivs)/4, func(j int) bool {
						return binary.BigEndian.Uint32(ivs[j*4:]) >= key
					})
					if n < len(ivs)/4 && binary.BigEndian.Uint32(ivs[n*4:]) == key {
						item.Status = Registered
					}
				}
				if !yield(item) {
					return
				}
			}
			prev, prevOffset = r, i
		}
	}
}
