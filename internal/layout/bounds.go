package layout

import (
	"cmp"
	"slices"
)

// A boundary array holds a set of keys as the points where membership
// changes. The array is sorted and strictly increasing. An even index holds
// the first key of a range. An odd index holds the first key after a range.
// If the last range ends at the highest key, the array omits the end
// boundary of that range, so the length is odd.
//
// A key is in the set if the count of boundaries at or below the key is
// odd.

// Span is an inclusive range of keys.
type Span[K any] struct{ From, To K }

// Op is a set operation for Merge4 and Merge6.
type Op uint8

// The set operations.
const (
	Union Op = iota
	Intersect
	Subtract
)

// FromSpans4 returns the boundary array for the union of spans. The spans
// can be in any order and can overlap. Each span must have From at or
// below To. FromSpans4 sorts spans in place.
func FromSpans4(spans []Span[uint32]) []uint32 {
	// The extra slice pays for itself on large, unordered batches.
	if len(spans) >= 1<<16 && mixedOrder4(spans) {
		radix4(spans)
	} else {
		slices.SortFunc(spans, func(a, b Span[uint32]) int { return cmp.Compare(a.From, b.From) })
	}
	return fromSortedSpans(spans, &ops4)
}

// FromSpans6 is FromSpans4 for IPv6 keys.
func FromSpans6(spans []Span[U128]) []U128 {
	slices.SortFunc(spans, func(a, b Span[U128]) int { return a.From.Compare(b.From) })
	return fromSortedSpans(spans, &ops6)
}

// Spans4 returns the ranges in b, in order.
func Spans4(b []uint32) []Span[uint32] { return toSpans(b, &ops4) }

// Spans6 is Spans4 for IPv6 keys.
func Spans6(b []U128) []Span[U128] { return toSpans(b, &ops6) }

// Rank4 returns the count of boundaries in b that are at or below x.
//
// The search has no branch that depends on the data. With random queries,
// a search that branches on each comparison spends most of its time on
// branch mispredictions.
func Rank4(b []uint32, x uint32) int {
	base, n := 0, len(b)
	for n > 1 {
		half := n >> 1
		// above is 1 if b[base+half-1] > x, and 0 if not.
		above := int((uint64(x) - uint64(b[base+half-1])) >> 63)
		base += half &^ -above
		n -= half
	}
	if n == 1 {
		base += 1 - int((uint64(x)-uint64(b[base]))>>63)
	}
	return base
}

// Rank6 is Rank4 for IPv6 keys.
//
// The search has no branch for an array of at most branchFreeMax6
// boundaries. A longer array gets a search that branches on each
// comparison. The limit is from benchmarks of sets with the shape of a
// routing table. There, prefix queries on 100,000 ranges or more were 2 to
// 5% faster with branches: each step is a cache miss, and a predicted
// branch lets the CPU load the next entry early. With random keys the
// search with no branch is faster at every size.
func Rank6(b []U128, x U128) int {
	if len(b) > branchFreeMax6 {
		return rank6Branching(b, x)
	}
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

// Contains4 reports whether x is in b.
func Contains4(b []uint32, x uint32) bool { return Rank4(b, x)&1 == 1 }

// Contains6 is Contains4 for IPv6 keys.
func Contains6(b []U128, x U128) bool { return Rank6(b, x)&1 == 1 }

// Merge4 returns a new boundary array for a op b.
func Merge4(a, b []uint32, op Op) []uint32 { return merge(a, b, op, &ops4) }

// Merge6 is Merge4 for IPv6 keys.
func Merge6(a, b []U128, op Op) []U128 { return merge(a, b, op, &ops6) }

// Complement4 returns a new boundary array for every key that is not in b.
func Complement4(b []uint32) []uint32 { return complement(b, &ops4) }

// Complement6 is Complement4 for IPv6 keys.
func Complement6(b []U128) []U128 { return complement(b, &ops6) }

// Overlaps4 reports whether a and b share a key.
func Overlaps4(a, b []uint32) bool { return overlaps(a, b, &ops4) }

// Overlaps6 is Overlaps4 for IPv6 keys.
func Overlaps6(a, b []U128) bool { return overlaps(a, b, &ops6) }

// The standard sort does less work on ordered and nearly ordered spans.
func mixedOrder4(spans []Span[uint32]) bool {
	up, down := 0, 0
	prev := spans[0].From
	for _, s := range spans[1:] {
		if s.From < prev {
			down++
		} else if s.From > prev {
			up++
		}
		// A handful of additions to an ordered list should stay on the standard sort.
		if up >= 8 && down >= 8 {
			return true
		}
		prev = s.From
	}
	return false
}

// radix4 sorts large batches by the start address. Skip bytes shared by all spans.
func radix4(spans []Span[uint32]) {
	var counts [4][256]int
	for _, s := range spans {
		counts[0][byte(s.From)]++
		counts[1][byte(s.From>>8)]++
		counts[2][byte(s.From>>16)]++
		counts[3][byte(s.From>>24)]++
	}
	src, dst := spans, make([]Span[uint32], len(spans))
	for i := range counts {
		c := &counts[i]
		shift := uint(i * 8)
		if c[byte(src[0].From>>shift)] == len(src) {
			continue
		}
		n := 0
		for j, v := range c {
			c[j], n = n, n+v
		}
		for _, s := range src {
			digit := byte(s.From >> shift)
			dst[c[digit]] = s
			c[digit]++
		}
		src, dst = dst, src
	}
	// An odd number of passes leaves the result in the temporary slice.
	copy(spans, src)
}

func fromSortedSpans[K any](spans []Span[K], ops *keyOps[K]) []K {
	out := make([]K, 0, 2*len(spans))
	for i := 0; i < len(spans); {
		from, to := spans[i].From, spans[i].To
		end, bounded := ops.next(to)
		i++
		// Join each later span that overlaps this span or starts right
		// after it.
		for i < len(spans) && (!bounded || ops.compare(spans[i].From, end) <= 0) {
			if ops.compare(spans[i].To, to) > 0 {
				to = spans[i].To
				end, bounded = ops.next(to)
			}
			i++
		}
		out = append(out, from)
		if bounded {
			out = append(out, end)
		}
	}
	return trim(out)
}

func toSpans[K any](b []K, ops *keyOps[K]) []Span[K] {
	out := make([]Span[K], 0, (len(b)+1)/2)
	for i := 0; i+1 < len(b); i += 2 {
		out = append(out, Span[K]{b[i], ops.prev(b[i+1])})
	}
	if len(b)&1 == 1 {
		out = append(out, Span[K]{b[len(b)-1], ops.highest})
	}
	return out
}

// branchFreeMax6 is the longest array that Rank6 searches with no branch.
const branchFreeMax6 = 4096

// rank6Branching is Rank6 with a branch on each comparison.
func rank6Branching(b []U128, x U128) int {
	lo, hi := 0, len(b)
	for lo < hi {
		m := int(uint(lo+hi) >> 1)
		if b[m].Hi < x.Hi || (b[m].Hi == x.Hi && b[m].Lo <= x.Lo) {
			lo = m + 1
		} else {
			hi = m
		}
	}
	return lo
}

func merge[K any](a, b []K, op Op, ops *keyOps[K]) []K {
	out := make([]K, 0, len(a)+len(b))
	var inA, inB, inOut bool
	for i, j := 0, 0; i < len(a) || j < len(b); {
		k, stepA, stepB := nextBoundary(a, b, i, j, ops)
		if stepA {
			i++
			inA = !inA
		}
		if stepB {
			j++
			inB = !inB
		}
		if in := op.apply(inA, inB); in != inOut {
			out = append(out, k)
			inOut = in
		}
	}
	return trim(out)
}

func complement[K any](b []K, ops *keyOps[K]) []K {
	var lowest K
	if len(b) > 0 && ops.compare(b[0], lowest) == 0 {
		return slices.Clone(b[1:])
	}
	out := make([]K, 0, len(b)+1)
	out = append(out, lowest)
	return append(out, b...)
}

func overlapsIndexed[K any](b []K, intersects func(K, K) bool, ops *keyOps[K]) bool {
	for len(b) >= 2 {
		if intersects(b[0], ops.prev(b[1])) {
			return true
		}
		b = b[2:]
	}
	return len(b) != 0 && intersects(b[0], ops.highest)
}

func overlaps[K any](a, b []K, ops *keyOps[K]) bool {
	var inA, inB bool
	for i, j := 0, 0; i < len(a) || j < len(b); {
		// An array with no boundaries left and no open range cannot
		// overlap the rest of the other array.
		if (i == len(a) && !inA) || (j == len(b) && !inB) {
			return false
		}
		_, stepA, stepB := nextBoundary(a, b, i, j, ops)
		if stepA {
			i++
			inA = !inA
		}
		if stepB {
			j++
			inB = !inB
		}
		if inA && inB {
			return true
		}
	}
	return false
}

// nextBoundary returns the lower of a[i] and b[j] and which of the two
// arrays hold that key. At least one of i and j must be in range.
func nextBoundary[K any](a, b []K, i, j int, ops *keyOps[K]) (k K, stepA, stepB bool) {
	if j == len(b) {
		return a[i], true, false
	}
	if i == len(a) {
		return b[j], false, true
	}
	c := ops.compare(a[i], b[j])
	if c <= 0 {
		return a[i], true, c == 0
	}
	return b[j], false, true
}

func (op Op) apply(inA, inB bool) bool {
	switch op {
	case Union:
		return inA || inB
	case Intersect:
		return inA && inB
	case Subtract:
		return inA && !inB
	default:
		panic("layout: unknown Op")
	}
}

// trim returns b in an array of its own length if more than 1/8 of the
// capacity of b is unused. A result can be far shorter than the inputs that
// set its capacity, and a set lives long.
func trim[K any](b []K) []K {
	if cap(b)-len(b) > cap(b)/8 {
		return slices.Clone(b)
	}
	return b
}
