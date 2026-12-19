package resource

const (
	maxProgressiveScans = 16
	unseenCoefficient   = 0
	fullPrecision       = 0xff
)

type progression [3][64]byte

func (p *progression) add(frame, scan []byte) bool {
	if len(scan) < 6 || scan[0] > frame[5] || len(scan) != 4+2*int(scan[0]) {
		return false
	}
	tail := scan[len(scan)-3:]
	start, end := tail[0], tail[1]
	if start > end || end > 63 || (start == 0 && end != 0) || (start != 0 && scan[0] != 1) {
		return false
	}
	high, low := tail[2]>>4, tail[2]&15
	if high > 13 || low > 13 || (high != 0 && high != low+1) {
		return false
	}
	nextHigh := low
	if low == 0 {
		nextHigh = fullPrecision
	}
	component := 0
	for i := 1; i < len(scan)-3; i += 2 {
		id, tables := scan[i], scan[i+1]
		if tables>>4 > 3 || tables&15 > 3 {
			return false
		}
		for component < int(frame[5]) && frame[6+3*component] != id {
			component++
		}
		if component == int(frame[5]) || (start != 0 && p[component][0] == unseenCoefficient) {
			return false
		}
		for k := start; k <= end; k++ {
			if p[component][k] != high {
				return false
			}
			p[component][k] = nextHigh
		}
		component++
	}
	return true
}

func (p *progression) complete(frame []byte) bool {
	for _, band := range p[:frame[5]] {
		for _, level := range band {
			if level != fullPrecision {
				return false
			}
		}
	}
	return true
}
