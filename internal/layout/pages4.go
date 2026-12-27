package layout

import "math/bits"

// Each /16 selects a page of 256 membership bits, one per /24.
// Indexes past the last page select /16s that need exact boundaries.
type pages4 struct {
	specialIndex *Jump4
	pages        [][4]uint64
	starts       []uint32 // rank before each page
	prefixes     []uint16 // /16s with boundaries, in order
	low          []byte   // third octet at each boundary, unused in exceptional /16s
	exceptions   []exception4
	special      []uint32 // full boundaries for exceptional /16s
	index        [1 << 16]uint16
}

type exception4 struct {
	base   uint32 // rank before this /16
	lo, hi uint32 // indexes in special
}

// newPages4 returns nil if a jump table is a better fit.
func newPages4(b []uint32) *pages4 {
	// The /16 index alone costs 128 KiB.
	if len(b) < 1<<17 {
		return nil
	}
	// Consecutive empty /16s share one page. Their rank is constant.
	n, active, extra, exact := 0, 0, 0, 0
	prev := -1
	for i := 0; i < len(b); {
		h := int(b[i] >> 16)
		n += min(h-prev, 2)
		active++
		prev = h
		start := i
		var low uint32
		for i < len(b) && int(b[i]>>16) == h {
			low |= b[i]
			i++
		}
		if low&255 != 0 {
			extra++
			// One fine boundary puts this whole /16 in special.
			// Limit its full keys to half a byte per input boundary.
			exact += i - start
			if exact > len(b)/8 {
				return nil
			}
		}
	}
	if prev < 1<<16-1 {
		n++
	}
	// Require eight boundaries per bitmap page on average.
	if n-extra > len(b)/8 {
		return nil
	}
	p := &pages4{
		pages:      make([][4]uint64, n-extra),
		starts:     make([]uint32, n-extra),
		prefixes:   make([]uint16, 0, active),
		low:        make([]byte, len(b)),
		exceptions: make([]exception4, 0, extra),
		special:    make([]uint32, 0, exact),
	}
	p.init(b)
	// Index the full keys together if the average /16 would need
	// a child table. Use init to avoid building another bitmap.
	if exact > maxBucket*extra {
		p.specialIndex = new(Jump4)
		p.specialIndex.init(p.special, 1)
	}
	return p
}

func (p *pages4) init(b []uint32) {
	pos, page := 0, 0
	for h := 0; h < len(p.index); {
		next := len(p.index)
		if pos < len(b) {
			next = int(b[pos] >> 16)
		}
		if h < next {
			p.starts[page] = uint32(pos)
			if pos&1 != 0 {
				for w := range p.pages[page] {
					p.pages[page][w] = ^uint64(0)
				}
			}
			for ; h < next; h++ {
				p.index[h] = uint16(page)
			}
			page++
			continue
		}
		p.prefixes = append(p.prefixes, uint16(h))
		begin := pos
		var mask [4]uint64
		var low uint32
		for pos < len(b) && int(b[pos]>>16) == h {
			k := b[pos]
			low |= k
			p.low[pos] = byte(k >> 8)
			mask[k>>14&3] |= 1 << (k >> 8 & 63)
			pos++
		}
		if low&255 != 0 {
			p.index[h] = uint16(len(p.pages) + len(p.exceptions))
			lo := len(p.special)
			p.special = append(p.special, b[begin:pos]...)
			p.exceptions = append(
				p.exceptions,
				exception4{uint32(begin), uint32(lo), uint32(len(p.special))},
			)
		} else {
			p.index[h] = uint16(page)
			p.starts[page] = uint32(begin)
			p.pages[page] = membership(mask, begin)
			page++
		}
		h++
	}
}

// membership turns boundary bits into membership bits. Each step doubles
// the number of lower bits whose parity contributes to a bit.
func membership(changes [4]uint64, rank int) [4]uint64 {
	for i, v := range changes {
		v ^= v << 1
		v ^= v << 2
		v ^= v << 4
		v ^= v << 8
		v ^= v << 16
		v ^= v << 32
		v ^= -uint64(rank & 1)
		changes[i] = v
		rank = int(v >> 63)
	}
	return changes
}

func (p *pages4) start(h uint16) int {
	i := int(p.index[h])
	if i < len(p.pages) {
		return int(p.starts[i])
	}
	return int(p.exceptions[i-len(p.pages)].base)
}

func (p *pages4) exception(i int, x uint32) int {
	ex := p.exceptions[i-len(p.pages)]
	if p.specialIndex != nil {
		// The index counts earlier exceptions. Add only the aligned keys.
		return int(ex.base-ex.lo) + p.specialIndex.Rank(x)
	}
	return int(ex.base) + Rank4(p.special[ex.lo:ex.hi], x)
}

// Adjacent bits differ at a boundary. The low rank bit gives the
// membership just before each word.
func (p *pages4) rankOf(i int, x uint32) int {
	r := int(p.starts[i])
	w := x >> 14 & 3
	for _, v := range p.pages[i][:w] {
		r += bits.OnesCount64(v ^ v<<1 ^ uint64(r&1))
	}
	v := p.pages[i][w]
	return r + bits.OnesCount64((v^v<<1^uint64(r&1))<<(63-(x>>8&63)))
}

// spanMask4 selects the /24s in a span that fits in one word.
func spanMask4(from, to uint32) uint64 {
	return (^uint64(0) << (from >> 8 & 63)) & (^uint64(0) >> (63 - (to >> 8 & 63)))
}
