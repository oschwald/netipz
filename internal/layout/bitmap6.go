package layout

import (
	"math/bits"
	"slices"
)

// bitmap6 indexes sets whose boundaries mostly fall on /48s. The first
// two tables select a /24. Each page holds membership at the start of
// its 256 children and marks the children that need a closer look.
type bitmap6 struct {
	fineIndex *Jump6
	index24   []uint16
	pages32   []page6
	leaves    []uint32
	small     [][4]uint16
	pages40   []page6
	pages48   [][4]uint64
	exact     []exact6

	// For rank and iteration, store bits 16 through 47 of each aligned
	// boundary, grouped by /16. Keep the other boundaries in full.
	prefixes []uint16 // populated /16s in row order, including rows with only fine keys
	starts   []uint32 // first aligned key in each row, then len(keys)
	keys     []uint32
	fine     []U128

	// In both tables, 0 means empty and 1 means full. The other entries
	// index a row in index24 or a page in pages32.
	index16 [1 << 16]uint16
}

type page6 struct {
	members  [4]uint64
	children [4]uint64
	base     uint32   // first entry in leaves or pages48
	rank     [4]uint8 // children before each word, at most 192
}

// Each /32 with interior boundaries gets one entry in leaves. The top
// two bits select a /40 page, a range of aligned keys for an exact
// search, or up to four /48 offsets. For the offsets, the next two bits
// hold the count minus one.
const (
	leafPage       uint32 = 1 << 30
	leafExact      uint32 = 2 << 30
	leafCountShift        = 28
	leafIndexMask         = 1<<leafCountShift - 1
)

// exact6 is the range in keys of the aligned boundaries inside one /32.
type exact6 struct{ lo, hi uint32 }

type sizes6 struct {
	rows, pages, leaves, small, mid, last int
	fine, exact, exactLeaves              int
}

func newBitmap6(b []U128) *bitmap6 {
	// The /16 table alone costs 128 KiB. The upper limit keeps page
	// counts and leaf indexes within the space reserved for them.
	if len(b) < 1<<15 || len(b) > 1<<25 {
		return nil
	}
	size, ok := measure6(b)
	if !ok {
		return nil
	}
	t := &bitmap6{
		index24:  make([]uint16, size.rows*256),
		pages32:  make([]page6, 2, size.pages+2),
		leaves:   make([]uint32, 0, size.leaves),
		small:    make([][4]uint16, 0, size.small),
		pages40:  make([]page6, 0, size.mid),
		pages48:  make([][4]uint64, 0, size.last),
		exact:    make([]exact6, 0, size.exactLeaves),
		prefixes: make([]uint16, size.rows),
		starts:   make([]uint32, size.rows+1),
		keys:     make([]uint32, 0, len(b)-size.fine),
		fine:     make([]U128, 0, size.fine),
	}
	t.init(b)
	// Index large groups of finer routes. init builds only a jump table,
	// so the extra keys cannot trigger another bitmap.
	if len(t.fine) >= 256 {
		t.fineIndex = new(Jump6)
		t.fineIndex.init(t.fine, 1)
	}
	return t
}

// measure6 sizes the tables before allocating them. Avoid building a
// large bitmap only to discard it for a sparse or unaligned set.
func measure6(b []U128) (sizes6, bool) {
	var s sizes6
	// At most a quarter of the keys can use full addresses. The byte
	// budget below also accounts for the index over these keys.
	for _, x := range b {
		if !aligned48(x) {
			s.fine++
			if s.fine > len(b)/4 {
				return sizes6{}, false
			}
		}
	}
	for i := 0; i < len(b); {
		x := b[i]
		if i == 0 || b[i-1].Hi>>48 != x.Hi>>48 {
			s.rows++
		}
		if i == 0 || b[i-1].Hi>>40 != x.Hi>>40 {
			s.pages++
		}
		// Only boundaries strictly inside this /32 need a leaf.
		end := groupEnd(b, i, 32)
		if uint32(x.Hi) == 0 && x.Lo == 0 {
			i++
		}
		if i < end {
			s.addLeaf(b[i:end])
			// A single fine boundary sends its entire /32 to rank.
			// Keep the jump table if most keys would need that search.
			if s.exact > len(b)/2 {
				return sizes6{}, false
			}
		}
		i = end
	}
	// Reserve two entries for empty and full blocks in each uint16 table.
	if s.rows+2 > 1<<16 || s.pages+2 > 1<<16 {
		return sizes6{}, false
	}
	// Budget 13 bytes per boundary for the bitmap tables. Each fine
	// key also needs 12 extra bytes and up to three levels of offsets.
	bytes := 1<<17 + s.rows*512 + (s.pages+2+s.mid)*72 + s.leaves*4 + s.small*8 + s.last*32 + s.exactLeaves*8
	// Each populated /16 needs a prefix and an offset. Gaps cost nothing.
	startBytes := 6*s.rows + 4
	return s, bytes+startBytes+s.fine*(12+4*maxDepth) <= len(b)*13
}

func aligned48(x U128) bool { return x.Lo == 0 && uint16(x.Hi) == 0 }

// groupEnd returns the first index after the group that shares the
// high bits of b[i]. shift counts the unused bits in the high word.
func groupEnd(b []U128, i int, shift uint) int {
	prefix := b[i].Hi >> shift
	i++
	for i < len(b) && b[i].Hi>>shift == prefix {
		i++
	}
	return i
}

func (s *sizes6) addLeaf(b []U128) {
	s.leaves++
	pages := 0
	for i, x := range b {
		if !aligned48(x) {
			s.exact += len(b)
			s.exactLeaves++
			return
		}
		if uint8(x.Hi>>16) != 0 &&
			(i == 0 || b[i-1].Hi>>24 != x.Hi>>24 || uint8(b[i-1].Hi>>16) == 0) {
			pages++
		}
	}
	if len(b) <= 4 {
		s.small++
		return
	}
	s.mid++
	s.last += pages
}

// init fills the /16 and /24 tables. A gap belongs to the set if the
// preceding boundary count is odd.
func (t *bitmap6) init(b []U128) {
	for w := range t.pages32[1].members {
		t.pages32[1].members[w] = ^uint64(0)
	}
	pos, row := 0, 0
	for h := range t.index16 {
		if pos == len(b) || int(b[pos].Hi>>48) != h {
			t.index16[h] = uint16(pos & 1)
			continue
		}
		t.index16[h] = uint16(row + 2)
		t.prefixes[row] = uint16(h)
		slots := t.index24[row<<8 : row<<8+256]
		row++
		for i := range slots {
			if pos == len(b) || int(b[pos].Hi>>40) != h<<8|i {
				slots[i] = uint16(pos & 1)
				continue
			}
			end := groupEnd(b, pos, 40)
			slots[i] = uint16(len(t.pages32))
			t.pages32 = append(t.pages32, t.page(b[pos:end], pos, 32))
			pos = end
		}
		t.starts[row] = uint32(len(t.keys))
	}
}

// page builds a /32 or /40 membership page. A boundary at the start
// of a block toggles that bit. Each interior boundary toggles the next
// bit and needs a child to resolve lookups inside the block.
func (t *bitmap6) page(b []U128, before int, shift uint) page6 {
	pg := page6{base: uint32(len(t.leaves))}
	if shift == 24 {
		pg.base = uint32(len(t.pages48))
	}
	var changes [4]uint64
	for i := 0; i < len(b); {
		x := b[i]
		bit := int(uint8(x.Hi >> shift))
		end := groupEnd(b, i, shift)
		if shift == 32 {
			t.addKeys(b[i:end])
		}
		if x.Hi&(1<<shift-1) == 0 && x.Lo == 0 {
			changes[bit>>6] ^= 1 << (bit & 63)
			i++
		}
		if i < end {
			pg.children[bit>>6] |= 1 << (bit & 63)
			if shift == 32 {
				t.addLeaf(b[i:end], before+i)
			} else {
				var mask [4]uint64
				for _, k := range b[i:end] {
					v := uint8(k.Hi >> 16)
					mask[v>>6] |= 1 << (v & 63)
				}
				t.pages48 = append(t.pages48, membership(mask, before+i))
			}
			if (end-i)&1 != 0 && bit < 255 {
				next := bit + 1
				changes[next>>6] ^= 1 << (next & 63)
			}
		}
		i = end
	}
	pg.members = membership(changes, before)
	n := 0
	for w, v := range pg.children {
		pg.rank[w] = uint8(n)
		n += bits.OnesCount64(v)
	}
	return pg
}

// addKeys must see each /32 before addLeaf does.
func (t *bitmap6) addKeys(b []U128) {
	for _, x := range b {
		if aligned48(x) {
			t.keys = append(t.keys, uint32(x.Hi>>16))
		} else {
			t.fine = append(t.fine, x)
		}
	}
}

func (t *bitmap6) addLeaf(b []U128, before int) {
	aligned := 0
	for _, x := range b {
		if aligned48(x) {
			aligned++
		}
	}
	if aligned < len(b) {
		t.leaves = append(t.leaves, leafExact|uint32(len(t.exact)))
		hi := len(t.keys)
		t.exact = append(t.exact, exact6{uint32(hi - aligned), uint32(hi)})
		return
	}
	if len(b) <= 4 {
		var keys [4]uint16
		for i, x := range b {
			keys[i] = uint16(x.Hi >> 16)
		}
		t.leaves = append(t.leaves, uint32(len(b)-1)<<leafCountShift|uint32(len(t.small)))
		t.small = append(t.small, keys)
		return
	}
	t.leaves = append(t.leaves, leafPage|uint32(len(t.pages40)))
	t.pages40 = append(t.pages40, t.page(b, before, 24))
}

func (t *bitmap6) contains(row uint16, x U128) bool {
	p := &t.pages32[t.index24[int(row-2)<<8|int(uint8(x.Hi>>40))]]
	bit := uint8(x.Hi >> 32)
	w, mask := bit>>6, uint64(1)<<(bit&63)
	in := p.members[w]&mask != 0
	if p.children[w]&mask == 0 {
		return in
	}
	leaf := t.leaves[p.child(w, mask)]
	switch {
	case leaf < leafPage:
		a := t.small[leaf&leafIndexMask]
		n := leaf>>leafCountShift + 1
		k := uint32(uint16(x.Hi >> 16))
		// Zero padding never contributes a sign bit. As in Jump4.Contains,
		// the parity of keys above x gives the parity at or below x.
		above := (k - uint32(a[0])) ^ (k - uint32(a[1])) ^ (k - uint32(a[2])) ^ (k - uint32(a[3]))
		return in != ((n^above>>31)&1 == 1)
	case leaf >= leafExact:
		// Count the aligned and the fine boundaries separately. An internal
		// /48 is often above or below every aligned key in its /32.
		ex := &t.exact[leaf&leafIndexMask]
		lo, hi := ex.lo, ex.hi
		if lo < hi {
			k := uint32(x.Hi >> 16)
			if k < t.keys[lo] {
				hi = lo
			} else if k < t.keys[hi-1] {
				hi = lo + uint32(Rank4(t.keys[lo:hi], k))
			}
		}
		if t.fineIndex != nil {
			return (int(hi)+t.fineIndex.Rank(x))&1 != 0
		}
		return (int(hi)+Rank6(t.fine, x))&1 != 0
	default:
		next := &t.pages40[leaf&leafIndexMask]
		bit = uint8(x.Hi >> 24)
		w, mask = bit>>6, uint64(1)<<(bit&63)
		if next.children[w]&mask == 0 {
			return next.members[w]&mask != 0
		}
		last := &t.pages48[next.child(w, mask)]
		bit = uint8(x.Hi >> 16)
		return last[bit>>6]&(uint64(1)<<(bit&63)) != 0
	}
}

func (p *page6) child(word uint8, mask uint64) int {
	return int(p.base) + int(p.rank[word]) + bits.OnesCount64(p.children[word]&(mask-1))
}

// rank adds the ranks in two disjoint sorted lists.
func (t *bitmap6) rank(x U128) int {
	h := uint16(x.Hi >> 48)
	row := int(t.index16[h]) - 2
	var r int
	if row < 0 {
		// An empty or full /16 has no row. Its rank is the rank
		// before the next populated /16, or the total at the end.
		i, _ := slices.BinarySearch(t.prefixes, h)
		r = int(t.starts[i])
	} else {
		lo, hi := t.starts[row], t.starts[row+1]
		r = int(lo) + Rank4(t.keys[lo:hi], uint32(x.Hi>>16))
	}
	if t.fineIndex != nil {
		return r + t.fineIndex.Rank(x)
	}
	if len(t.fine) > 0 {
		r += Rank6(t.fine, x)
	}
	return r
}

// Within one /48, only fine keys can change membership.
func (t *bitmap6) uniform48(from, to U128) bool {
	return from.Hi>>16 == to.Hi>>16 &&
		(len(t.fine) == 0 || to.Hi < t.fine[0].Hi || from.Hi > t.fine[len(t.fine)-1].Hi)
}
