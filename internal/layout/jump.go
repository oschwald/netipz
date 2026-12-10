package layout

import "math/bits"

// jumpBucketBits sets the size of the jump table. The table has one bucket
// for each 2^jumpBucketBits boundaries, up to 2^16 buckets.
const jumpBucketBits = 3

// Jump4 is a boundary array with a jump table on the top bits of the key.
// A lookup reads one table entry, then searches only the boundaries that
// share those top bits.
//
// The table grows with the array. A small array gets a table with one
// bucket, and the lookup is then a search of the whole array.
type Jump4 struct {
	b []uint32
	// offsets[h] is the count of boundaries whose top bits are below h.
	offsets []uint32
	shift   uint8
}

// NewJump4 returns a Jump4 for the boundary array b. It keeps b and does
// not copy it, so b must not change.
func NewJump4(b []uint32) *Jump4 {
	tableBits := min(max(bits.Len(uint(len(b)))-jumpBucketBits, 0), 16)
	j := &Jump4{
		b:       b,
		offsets: make([]uint32, 1<<tableBits+1),
		shift:   uint8(32 - tableBits),
	}
	for _, k := range b {
		j.offsets[k>>j.shift+1]++
	}
	for h := 1; h < len(j.offsets); h++ {
		j.offsets[h] += j.offsets[h-1]
	}
	return j
}

// Contains reports whether x is in the set.
func (j *Jump4) Contains(x uint32) bool {
	h := x >> j.shift
	lo, hi := j.offsets[h], j.offsets[h+1]
	return (int(lo)+Rank4(j.b[lo:hi], x))&1 == 1
}

// smallBucket is the most boundaries that Jump6 searches with the
// branch-free search. A bucket of this size fits in a few cache lines,
// where the branch-free search is the faster one.
const smallBucket = 64

// Jump6 is Jump4 for IPv6 keys. The table index comes from the bits of the
// top half of the key that follow the common prefix of all boundaries.
// Almost all global IPv6 addresses share their top 3 bits, so the top bits
// alone would put every boundary in a few buckets.
type Jump6 struct {
	b       []U128
	offsets []uint32
	// prefixBits is the count of top bits that all boundaries share.
	prefixBits uint8
	// indexShift moves the index bits to the bottom of a uint64.
	indexShift uint8
}

// NewJump6 returns a Jump6 for the boundary array b. It keeps b and does
// not copy it, so b must not change.
func NewJump6(b []U128) *Jump6 {
	tableBits, prefixBits := 0, 0
	if len(b) > 0 {
		prefixBits = bits.LeadingZeros64(b[0].Hi ^ b[len(b)-1].Hi)
		tableBits = min(max(bits.Len(uint(len(b)))-jumpBucketBits, 0), 16, 64-prefixBits)
	}
	j := &Jump6{
		b:          b,
		offsets:    make([]uint32, 1<<tableBits+1),
		prefixBits: uint8(prefixBits),
		indexShift: uint8(64 - tableBits),
	}
	for _, k := range b {
		j.offsets[j.index(k)+1]++
	}
	for h := 1; h < len(j.offsets); h++ {
		j.offsets[h] += j.offsets[h-1]
	}
	return j
}

// Contains reports whether x is in the set.
func (j *Jump6) Contains(x U128) bool {
	if len(j.b) == 0 {
		return false
	}
	// A key that does not share the common prefix is below or above every
	// boundary.
	prefixShift := 64 - j.prefixBits
	if xp, bp := x.Hi>>prefixShift, j.b[0].Hi>>prefixShift; xp != bp {
		return xp > bp && len(j.b)&1 == 1
	}
	h := j.index(x)
	lo, hi := j.offsets[h], j.offsets[h+1]
	bucket := j.b[lo:hi]
	if len(bucket) <= smallBucket {
		return (int(lo)+rankSmall6(bucket, x))&1 == 1
	}
	return (int(lo)+Rank6(bucket, x))&1 == 1
}

func (j *Jump6) index(k U128) uint64 {
	return k.Hi << j.prefixBits >> j.indexShift
}

// rankSmall6 is Rank6 with no branch that depends on the data.
func rankSmall6(b []U128, x U128) int {
	base, n := 0, len(b)
	for n > 1 {
		half := n >> 1
		base += half &^ -above6(b[base+half-1], x)
		n -= half
	}
	if n == 1 {
		base += 1 - above6(b[base], x)
	}
	return base
}

// above6 returns 1 if k > x, and 0 if not. It has no branch.
func above6(k, x U128) int {
	_, borrow := bits.Sub64(x.Lo, k.Lo, 0)
	_, borrow = bits.Sub64(x.Hi, k.Hi, borrow)
	return int(borrow)
}
