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
