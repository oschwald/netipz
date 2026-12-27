package layout

import (
	"math"
	"math/bits"
	"slices"
)

// A jump table splits a boundary array into buckets by the top bits of the
// key. A lookup reads one table entry, then counts the boundaries at or
// below the key in a short window that starts at the bucket.
//
// The window can be longer than the bucket. That is correct, because every
// boundary after the bucket is above the key and adds nothing to the count.
//
// The window is short on purpose. A CPU runs many lookups at the same time
// if each lookup is a few instructions that wait on one or two cache
// misses. In the benchmark, a window of 4 with a table of one bucket for
// each 1 to 2 boundaries was 2 to 3 times faster than a window of 16 with
// a table of a quarter of that size, at every set size.
//
// The table index comes from the bits that follow the common prefix of all
// boundaries. Almost all global IPv6 addresses share their top 3 bits, so
// the top bits alone would put every boundary in a few buckets.
//
// A bucket with more than maxBucket boundaries gets a jump table of its
// own. Real sets often hold many ranges in a few small networks, and one
// table cannot spread both the networks and the ranges inside them.

const (
	// bucketBits sets the size of a jump table. The bucket count is a
	// power of two, so the table has one bucket for each 2^(bucketBits-1)
	// to 2^bucketBits boundaries.
	bucketBits = 1
	// maxTableBits caps one jump table at 2^maxTableBits buckets.
	maxTableBits = 24
	// window is the count of boundaries in a window. Contains has the 4
	// comparisons written out, so it changes with this number.
	window = 4
	// maxBucket is the most boundaries in a bucket with no jump table of
	// its own. A lookup searches a bucket that is longer than the window
	// with a binary search.
	maxBucket = 32
	// maxDepth is the most jump tables that a lookup can walk. A set can
	// be made so that every table puts almost all of its boundaries in
	// one bucket. With no limit such a set had a table for each few bits
	// of the key, and a lookup in it was slower than a binary search.
	maxDepth = 3

	// The IPv6 filter records which /14s can contain a member.
	occupiedBits  = 14
	occupiedShift = 64 - occupiedBits
)

// Jump4 indexes IPv4 boundaries with a jump table or a /24 bitmap.
// Small sets use the boundary array alone.
//
//nolint:govet // The lookup benchmarks ran with this field order.
type Jump4 struct {
	b       []uint32
	offsets []uint32
	// If pages is non-nil, the jump table fields stay zero.
	pages *pages4
	// kids is nil if no bucket has a table of its own. Most tables have
	// none, and a small set must not pay for the fields.
	kids *kids[Jump4]
	// first and last are copies of the lowest and highest boundary.
	first, last uint32
	// prefixBits is the count of top bits that all boundaries share.
	prefixBits uint8
	// indexShift moves the index bits to the bottom of the key.
	indexShift uint8
}

// kids holds the tables of the buckets that have one.
type kids[J any] struct {
	// tables is in bucket order.
	tables []J
	// Bit h of bits is set if bucket h has a table. rank[w] is the count
	// of set bits in the words before word w, so the table for bucket h
	// is at rank[h/64] plus the count of set bits below bit h in its word.
	bits []uint64
	rank []uint32
}

// NewJump4 indexes b. The caller must not modify b.
func NewJump4(b []uint32) *Jump4 {
	checkLen(len(b))
	if pages := newPages4(b); pages != nil {
		return &Jump4{pages: pages}
	}
	j := new(Jump4)
	j.init(b, 1)
	return j
}

// Len returns the number of boundaries.
func (j *Jump4) Len() int {
	if j.pages != nil {
		return len(j.pages.low)
	}
	return len(j.b)
}

// Bounds returns the boundary array of j. The caller must not change it.
func (j *Jump4) Bounds() []uint32 {
	if j.pages == nil {
		return j.b
	}
	b := make([]uint32, j.Len())
	j.Blocks(func(pos int, base uint32, low []byte) {
		for i, k := range low {
			b[pos+i] = base | uint32(k)<<8
		}
	}, func(pos int, keys []uint32) { copy(b[pos:], keys) })
	return b
}

// Blocks visits the boundaries in order. Each call gives the starting
// index and either /24 offsets from a common /16 or full IPv4 keys.
// The caller must not change the slices.
func (j *Jump4) Blocks(aligned func(int, uint32, []byte), full func(int, []uint32)) {
	p := j.pages
	if p == nil {
		full(0, j.b)
		return
	}
	lo := 0
	for k, h := range p.prefixes {
		hi := len(p.low)
		if k+1 < len(p.prefixes) {
			hi = p.start(p.prefixes[k+1])
		}
		i := int(p.index[h])
		if i < len(p.pages) {
			aligned(lo, uint32(h)<<16, p.low[lo:hi])
		} else {
			ex := p.exceptions[i-len(p.pages)]
			full(lo, p.special[ex.lo:ex.hi])
		}
		lo = hi
	}
}

// Equal compares sets without rebuilding the boundaries. The boundaries
// alone determine which representation both sets use.
func (j *Jump4) Equal(o *Jump4) bool {
	a, b := j.pages, o.pages
	if a == nil || b == nil {
		return a == b && slices.Equal(j.b, o.b)
	}
	return a.index == b.index && slices.Equal(a.pages, b.pages) &&
		slices.Equal(a.exceptions, b.exceptions) &&
		slices.Equal(a.special, b.special)
}

// Overlaps reports whether j and o share a key.
func (j *Jump4) Overlaps(o *Jump4) bool {
	if j.pages == nil && o.pages == nil {
		return Overlaps4(j.b, o.b)
	}
	// Probe the bitmap with the other set's ranges. If both sets have
	// bitmaps, expand only the smaller one.
	if j.pages == nil || o.pages != nil && j.Len() < o.Len() {
		j, o = o, j
	}
	return overlapsIndexed(o.Bounds(), j.OverlapsSpan, &ops4)
}

// Contains reports whether x is in the set.
func (j *Jump4) Contains(x uint32) bool {
	if p := j.pages; p != nil {
		i := int(p.index[x>>16])
		if i < len(p.pages) {
			return p.pages[i][x>>14&3]>>(x>>8&63)&1 != 0
		}
		return p.exception(i, x)&1 == 1
	}
	// A set this small has no table.
	if len(j.b) < window {
		return Rank4(j.b, x)&1 == 1
	}
	rank := 0
	for {
		// A key outside the span of the boundaries does not share their
		// common prefix, so the table has no bucket for it.
		if x < j.first {
			return rank&1 == 1
		}
		if x >= j.last {
			return (rank+len(j.b))&1 == 1
		}
		h := j.index(x)
		lo, hi := int(j.offsets[h]), int(j.offsets[h+1])
		if hi-lo <= window {
			// The window must not run past the array, so it can start
			// before the bucket. Each boundary before the bucket is
			// below x, so the count stays right.
			start := min(lo, len(j.b)-window)
			// The top bit of k-b is set if the boundary b is above x.
			// The window has an even count of boundaries, so the count
			// above x is odd if the count at or below x is odd. The Go
			// compiler does not unroll a loop over the window.
			w, k := (*[4]uint32)(j.b[start:]), uint64(x)
			above := (k - uint64(w[0])) ^ (k - uint64(w[1])) ^ (k - uint64(w[2])) ^ (k - uint64(w[3]))
			return (uint64(rank+start)^above>>63)&1 == 1
		}
		rank += lo
		child := j.child(uint(h))
		if child == nil {
			return (rank+Rank4(j.b[lo:hi], x))&1 == 1
		}
		j = child
	}
}

// ContainsSpan reports whether every key of the span is in the set. The
// span starts at from and ends at to.
// from must not be above to.
func (j *Jump4) ContainsSpan(from, to uint32) bool {
	if p := j.pages; p != nil && from>>14 == to>>14 {
		if i := int(p.index[from>>16]); i < len(p.pages) {
			mask := spanMask4(from, to)
			return p.pages[i][from>>14&3]&mask == mask
		}
	}
	// Both ends must have the same odd rank. In a boundary array we can
	// check the next boundary directly instead of looking up the second rank.
	r := j.Rank(from)
	if j.pages != nil {
		return r&1 == 1 && j.Rank(to) == r
	}
	return r&1 == 1 && (r == len(j.b) || to < j.b[r])
}

// OverlapsSpan reports whether a key of the span is in the set. The span
// starts at from and ends at to.
// from must not be above to.
func (j *Jump4) OverlapsSpan(from, to uint32) bool {
	if p := j.pages; p != nil && from>>14 == to>>14 {
		if i := int(p.index[from>>16]); i < len(p.pages) {
			return p.pages[i][from>>14&3]&spanMask4(from, to) != 0
		}
	}
	// The span overlaps the set if from is in a range or a range starts
	// at or before to.
	r := j.Rank(from)
	if j.pages != nil {
		return r&1 == 1 || j.Rank(to) > r
	}
	return r&1 == 1 || (r < len(j.b) && j.b[r] <= to)
}

// Rank returns the count of boundaries at or below x.
// Rank and Contains both use the bitmap. Keep their jump table loops
// in sync. Calling Rank from Contains on that path was up to 5% slower.
func (j *Jump4) Rank(x uint32) int {
	if p := j.pages; p != nil {
		i := int(p.index[x>>16])
		if i < len(p.pages) {
			return p.rankOf(i, x)
		}
		return p.exception(i, x)
	}
	// A set this small has no table.
	if len(j.b) < window {
		return Rank4(j.b, x)
	}
	rank := 0
	for {
		// A key outside the span of the boundaries does not share their
		// common prefix, so the table has no bucket for it.
		if x < j.first {
			return rank
		}
		if x >= j.last {
			return rank + len(j.b)
		}
		h := j.index(x)
		lo, hi := int(j.offsets[h]), int(j.offsets[h+1])
		if hi-lo <= window {
			// The window must not run past the array, so it can start
			// before the bucket. Each boundary before the bucket is
			// below x, so the count stays right.
			start := min(lo, len(j.b)-window)
			// The top bit of k-b is set if the boundary b is above x.
			// The Go compiler does not unroll a loop over the window.
			w, k := (*[4]uint32)(j.b[start:]), uint64(x)
			above := (k-uint64(w[0]))>>63 + (k-uint64(w[1]))>>63 + (k-uint64(w[2]))>>63 + (k-uint64(w[3]))>>63
			return rank + start + window - int(above)
		}
		rank += lo
		child := j.child(uint(h))
		if child == nil {
			return rank + Rank4(j.b[lo:hi], x)
		}
		j = child
	}
}

func (j *Jump4) init(b []uint32, depth int) {
	// An empty array has no table. Contains looks at the length first.
	// The array itself goes too, so that every empty table is the same.
	if len(b) == 0 {
		return
	}
	j.b = b
	// Contains searches an array shorter than a window with no table.
	if len(b) < window {
		return
	}
	j.first, j.last = b[0], b[len(b)-1]
	prefixBits := bits.LeadingZeros32(j.first ^ j.last)
	tableBits := tableBitsFor(len(b), 32-prefixBits)
	j.prefixBits = uint8(prefixBits)
	j.indexShift = uint8(32 - tableBits)

	j.offsets = make([]uint32, 1<<tableBits+1)
	for _, k := range b {
		j.offsets[j.index(k)+1]++
	}
	for h := 1; h < len(j.offsets); h++ {
		j.offsets[h] += j.offsets[h-1]
	}

	// With a table of one bucket, a child would get the same boundaries as
	// this table and the recursion would not end.
	if tableBits == 0 || depth == maxDepth {
		return
	}
	buckets := len(j.offsets) - 1
	children := 0
	for h := range buckets {
		if j.offsets[h+1]-j.offsets[h] > maxBucket {
			children++
		}
	}
	if children == 0 {
		return
	}
	words := (buckets + 63) / 64
	k := &kids[Jump4]{
		tables: make([]Jump4, 0, children),
		bits:   make([]uint64, words),
		rank:   make([]uint32, words),
	}
	for h := range buckets {
		if h&63 == 0 {
			k.rank[h>>6] = uint32(len(k.tables))
		}
		lo, hi := j.offsets[h], j.offsets[h+1]
		if hi-lo <= maxBucket {
			continue
		}
		k.bits[h>>6] |= 1 << (h & 63)
		k.tables = k.tables[:len(k.tables)+1]
		k.tables[len(k.tables)-1].init(b[lo:hi], depth+1)
	}
	j.kids = k
}

// index returns the table index for k: the bits of k that follow the
// common prefix.
func (j *Jump4) index(k uint32) uint32 {
	// A table has at least 4 boundaries, so both counts are below 32.
	// The masks tell the compiler that, and it leaves out the code for
	// a shift by 32 or more.
	return k << (j.prefixBits & 31) >> (j.indexShift & 31)
}

// child returns the table for bucket h, or nil if the bucket has none.
func (j *Jump4) child(h uint) *Jump4 {
	k := j.kids
	if k == nil {
		return nil
	}
	word, bit := k.bits[h>>6], uint64(1)<<(h&63)
	if word&bit == 0 {
		return nil
	}
	return &k.tables[int(k.rank[h>>6])+bits.OnesCount64(word&(bit-1))]
}

// Jump6 uses a bitmap or a jump table. Large, sparse jump tables
// also use a filter to reject addresses in empty /14s.
//
//nolint:govet // The lookup benchmarks ran with this field order.
type Jump6 struct {
	bitmap      *bitmap6
	b           []U128
	offsets     []uint32
	kids        *kids[Jump6]
	occupied    *[1 << occupiedBits]bool
	first, last uint64 // high words of the first and last boundaries
	prefixBits  uint8
	// indexShift moves the index bits to the bottom of a uint64.
	indexShift uint8
	skipEmpty  bool
}

// NewJump6 indexes b. The caller must not modify b.
func NewJump6(b []U128) *Jump6 {
	checkLen(len(b))
	if bitmap := newBitmap6(b); bitmap != nil {
		return &Jump6{bitmap: bitmap}
	}
	j := new(Jump6)
	j.init(b, 1)
	if len(b) >= 1<<14 {
		j.occupied = occupied6(b)
	}
	return j
}

// Len returns the number of boundaries.
func (j *Jump6) Len() int {
	if j.bitmap != nil {
		return len(j.bitmap.keys) + len(j.bitmap.fine)
	}
	return len(j.b)
}

// Bounds returns the boundary array of j. The caller must not change it.
func (j *Jump6) Bounds() []U128 {
	if j.bitmap == nil {
		return j.b
	}
	b := make([]U128, j.Len())
	j.Blocks(func(pos int, base uint64, low []uint32) {
		for i, k := range low {
			b[pos+i].Hi = base | uint64(k)<<16
		}
	}, func(pos int, keys []U128) { copy(b[pos:], keys) })
	return b
}

// Blocks visits the boundaries in order. Each call gives the starting
// index and either /48 offsets from a common /16 or full IPv6 keys.
// The caller must not change the slices.
func (j *Jump6) Blocks(aligned func(int, uint64, []uint32), full func(int, []U128)) {
	t := j.bitmap
	if t == nil {
		full(0, j.b)
		return
	}
	// Merge runs of aligned keys with the intervening exact keys. An
	// aligned key comes first on equal high words because its low word is zero.
	fine := t.fine
	pos := 0
	for i, h := range t.prefixes {
		lo, hi := t.starts[i], t.starts[i+1]
		base := uint64(h) << 48
		for lo < hi {
			next := base | uint64(t.keys[lo])<<16
			n := 0
			for n < len(fine) && fine[n].Hi < next {
				n++
			}
			if n > 0 {
				full(pos, fine[:n])
				pos += n
				fine = fine[n:]
			}
			end := hi
			if len(fine) > 0 && fine[0].Hi < base|uint64(t.keys[hi-1])<<16 {
				end = lo + uint32(Rank4(t.keys[lo:hi], uint32(fine[0].Hi>>16)))
			}
			aligned(pos, base, t.keys[lo:end])
			pos += int(end - lo)
			lo = end
		}
	}
	if len(fine) > 0 {
		full(pos, fine)
	}
}

// Equal compares sets without rebuilding the boundaries. The boundaries
// alone determine which representation both sets use.
func (j *Jump6) Equal(o *Jump6) bool {
	a, b := j.bitmap, o.bitmap
	if a == nil || b == nil {
		return a == b && slices.Equal(j.b, o.b)
	}
	return slices.Equal(a.prefixes, b.prefixes) && slices.Equal(a.starts, b.starts) &&
		slices.Equal(a.keys, b.keys) && slices.Equal(a.fine, b.fine)
}

// Overlaps reports whether j and o share a key.
func (j *Jump6) Overlaps(o *Jump6) bool {
	if j.bitmap == nil && o.bitmap == nil {
		return Overlaps6(j.b, o.b)
	}
	// Probe the bitmap with the other set's ranges. If both sets have
	// bitmaps, expand only the smaller one.
	if j.bitmap == nil || o.bitmap != nil && j.Len() < o.Len() {
		j, o = o, j
	}
	return overlapsIndexed(o.Bounds(), j.OverlapsSpan, &ops6)
}

// Contains reports whether x is in the set.
func (j *Jump6) Contains(x U128) bool {
	if t := j.bitmap; t != nil {
		row := t.index16[x.Hi>>48]
		if row < 2 {
			return row == 1
		}
		return t.contains(row, x)
	}
	return (j.occupied == nil || j.occupied[x.Hi>>occupiedShift]) && j.Rank(x)&1 == 1
}

// ContainsSpan reports whether every key of the span is in the set. The
// span starts at from and ends at to.
// from must not be above to.
func (j *Jump6) ContainsSpan(from, to U128) bool {
	if j.bitmap != nil && j.bitmap.uniform48(from, to) {
		return j.Contains(from)
	}
	r := j.Rank(from)
	if j.bitmap != nil {
		return r&1 == 1 && j.Rank(to) == r
	}
	return r&1 == 1 && (r == len(j.b) || to.Compare(j.b[r]) < 0)
}

// OverlapsSpan reports whether a key of the span is in the set. The span
// starts at from and ends at to.
// from must not be above to.
func (j *Jump6) OverlapsSpan(from, to U128) bool {
	if j.bitmap != nil && j.bitmap.uniform48(from, to) {
		return j.Contains(from)
	}
	r := j.Rank(from)
	if j.bitmap != nil {
		return r&1 == 1 || j.Rank(to) > r
	}
	return r&1 == 1 || (r < len(j.b) && to.Compare(j.b[r]) >= 0)
}

// Rank returns the count of boundaries at or below x.
func (j *Jump6) Rank(x U128) int {
	if j.bitmap != nil {
		return j.bitmap.rank(x)
	}
	if len(j.b) < window {
		return Rank6(j.b, x)
	}
	rank := 0
	for {
		if x.Hi < j.first || x.Hi == j.first && x.Lo < j.b[0].Lo {
			return rank
		}
		if x.Hi > j.last || x.Hi == j.last && x.Lo >= j.b[len(j.b)-1].Lo {
			return rank + len(j.b)
		}
		h := j.index(x)
		lo, hi := int(j.offsets[h]), int(j.offsets[h+1])
		if j.skipEmpty && lo == hi {
			return rank + lo
		}
		if hi-lo <= window {
			start := min(lo, len(j.b)-window)
			w := (*[4]U128)(j.b[start:])
			above := above6(w[0], x) + above6(w[1], x) + above6(w[2], x) + above6(w[3], x)
			return rank + start + window - above
		}
		rank += lo
		child := j.child(uint(h))
		if child == nil {
			return rank + Rank6(j.b[lo:hi], x)
		}
		j = child
	}
}

func (j *Jump6) init(b []U128, depth int) {
	if len(b) == 0 {
		return
	}
	j.b = b
	if len(b) < window {
		return
	}
	j.first, j.last = b[0].Hi, b[len(b)-1].Hi
	prefixBits := commonPrefix6(b[0], b[len(b)-1])
	tableBits := tableBitsFor(len(b), 128-prefixBits)
	j.prefixBits = uint8(prefixBits)
	j.indexShift = uint8(64 - tableBits)

	j.offsets = make([]uint32, 1<<tableBits+1)
	for _, k := range b {
		j.offsets[j.index(k)+1]++
	}
	empty := 0
	for h := 1; h < len(j.offsets); h++ {
		if j.offsets[h] == 0 {
			empty++
		}
		j.offsets[h] += j.offsets[h-1]
	}

	// Skipping a boundary read pays for the branch on large arrays.
	// On smaller arrays the branch needs to be predictable too.
	buckets := len(j.offsets) - 1
	j.skipEmpty = len(b) >= 1<<19 || len(b) >= 1<<16 && empty*4 >= buckets*3

	// With a table of one bucket, a child would get the same boundaries as
	// this table and the recursion would not end.
	if tableBits == 0 || depth == maxDepth {
		return
	}
	children := 0
	for h := range buckets {
		if j.offsets[h+1]-j.offsets[h] > maxBucket {
			children++
		}
	}
	if children == 0 {
		return
	}
	words := (buckets + 63) / 64
	k := &kids[Jump6]{
		tables: make([]Jump6, 0, children),
		bits:   make([]uint64, words),
		rank:   make([]uint32, words),
	}
	for h := range buckets {
		if h&63 == 0 {
			k.rank[h>>6] = uint32(len(k.tables))
		}
		lo, hi := j.offsets[h], j.offsets[h+1]
		if hi-lo <= maxBucket {
			continue
		}
		k.bits[h>>6] |= 1 << (h & 63)
		k.tables = k.tables[:len(k.tables)+1]
		k.tables[len(k.tables)-1].init(b[lo:hi], depth+1)
	}
	j.kids = k
}

// occupied6 lets a lookup reject an address in an empty /14 before
// reading the jump table. Keep it only for large, sparse sets.
func occupied6(b []U128) *[1 << occupiedBits]bool {
	// Copy the filter to the heap only if we keep it.
	var occupied [1 << occupiedBits]bool
	count := 0
	for i := 0; i < len(b); i += 2 {
		last := len(occupied) - 1
		if i+1 < len(b) {
			// Mark the end bucket too. A false positive only costs a lookup.
			last = int(b[i+1].Hi >> occupiedShift)
		}
		for h := int(b[i].Hi >> occupiedShift); h <= last; h++ {
			if !occupied[h] {
				occupied[h] = true
				count++
				if count > len(occupied)/16 {
					return nil
				}
			}
		}
	}
	return new(occupied)
}

func (j *Jump6) index(k U128) uint64 {
	// A table has at least 4 boundaries, so s is below 64, and so is each
	// shift count below. The masks tell the compiler that, and it leaves
	// out the code for a shift by 64 or more.
	p, s := j.prefixBits, j.indexShift&63
	// The index bits are all in the high word. This is the usual case.
	if p <= s {
		return k.Hi << (p & 63) >> s
	}
	if p < 64 {
		return (k.Hi<<(p&63) | k.Lo>>((64-p)&63)) >> s
	}
	return k.Lo << ((p - 64) & 63) >> s
}

// child returns the table for bucket h, or nil if the bucket has none.
func (j *Jump6) child(h uint) *Jump6 {
	k := j.kids
	if k == nil {
		return nil
	}
	word, bit := k.bits[h>>6], uint64(1)<<(h&63)
	if word&bit == 0 {
		return nil
	}
	return &k.tables[int(k.rank[h>>6])+bits.OnesCount64(word&(bit-1))]
}

// tableBitsFor returns the count of index bits for a table over n
// boundaries whose keys differ in at most keyBits bits.
func tableBitsFor(n, keyBits int) int {
	return min(max(bits.Len(uint(n))-bucketBits, 0), maxTableBits, keyBits)
}

// commonPrefix6 returns the count of top bits that a and b share.
func commonPrefix6(a, b U128) int {
	if a.Hi != b.Hi {
		return bits.LeadingZeros64(a.Hi ^ b.Hi)
	}
	return 64 + bits.LeadingZeros64(a.Lo^b.Lo)
}

// above6 returns 1 if k > x, and 0 if not. It has no branch.
func above6(k, x U128) int {
	_, borrow := bits.Sub64(x.Lo, k.Lo, 0)
	_, borrow = bits.Sub64(x.Hi, k.Hi, borrow)
	return int(borrow)
}

// checkLen panics if a table cannot hold n boundaries. The offsets of a
// table are 32-bit counts.
func checkLen(n int) {
	if uint64(n) > math.MaxUint32 {
		panic("layout: a jump table holds at most 2^32-1 boundaries")
	}
}
