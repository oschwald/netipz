package layout

import (
	"math"
	"math/rand/v2"
	"net/netip"
	"reflect"
	"slices"
	"testing"
)

const max32 = math.MaxUint32

var max128 = U128{Hi: math.MaxUint64, Lo: math.MaxUint64}

func TestKeyRoundTrip(t *testing.T) {
	for _, s := range []string{"0.0.0.0", "255.255.255.255", "10.1.2.3"} {
		ip := netip.MustParseAddr(s)
		if got := Addr4(Key4(ip)); got != ip {
			t.Errorf("Addr4(Key4(%v)) = %v", ip, got)
		}
	}
	for _, s := range []string{
		"::",
		"ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff",
		"::ffff:10.0.0.1",
		"2001:db8::1",
	} {
		ip := netip.MustParseAddr(s)
		if got := Addr6(Key6(ip)); got != ip {
			t.Errorf("Addr6(Key6(%v)) = %v", ip, got)
		}
	}
	if got := Key4(netip.MustParseAddr("1.2.3.4")); got != 0x01020304 {
		t.Errorf("Key4(1.2.3.4) = %#x", got)
	}
	want := U128{Hi: 0x20010db800000000, Lo: 1}
	if got := Key6(netip.MustParseAddr("2001:db8::1")); got != want {
		t.Errorf("Key6(2001:db8::1) = %v", got)
	}
}

func TestU128Compare(t *testing.T) {
	a, b := U128{Hi: 1, Lo: 0}, U128{Hi: 0, Lo: math.MaxUint64}
	same := a
	if a.Compare(b) != 1 || b.Compare(a) != -1 || a.Compare(same) != 0 {
		t.Errorf("Compare is wrong for %v and %v", a, b)
	}
}

func TestFromSpans4(t *testing.T) {
	got := FromSpans4([]Span[uint32]{{31, 40}, {10, 20}, {15, 30}, {50, 50}})
	if want := []uint32{10, 41, 50, 51}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	// The end boundary of a range that ends at the highest key is omitted.
	got = FromSpans4([]Span[uint32]{{0xFFFFFFF0, max32}, {5, 9}, {0xFFFFFFFF, max32}})
	if want := []uint32{5, 10, 0xFFFFFFF0}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if !Contains4(got, max32) {
		t.Error("the set must contain the highest key")
	}
	wantSpans := []Span[uint32]{{5, 9}, {0xFFFFFFF0, max32}}
	if s := Spans4(got); !slices.Equal(s, wantSpans) {
		t.Errorf("Spans4 = %v, want %v", s, wantSpans)
	}

	if got := FromSpans4(nil); len(got) != 0 {
		t.Errorf("FromSpans4(nil) = %v", got)
	}
}

func TestFromSpans6(t *testing.T) {
	// The second span starts one past a Lo overflow of the first.
	got := FromSpans6([]Span[U128]{
		{U128{1, 0}, U128{1, 5}},
		{U128{0, 10}, U128{0, math.MaxUint64}},
	})
	if want := []U128{{0, 10}, {1, 6}}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	got = FromSpans6([]Span[U128]{{U128{5, 0}, max128}})
	if want := []U128{{5, 0}}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if !Contains6(got, max128) {
		t.Error("the set must contain the highest key")
	}
	wantSpans := []Span[U128]{{U128{5, 0}, max128}}
	if s := Spans6(got); !slices.Equal(s, wantSpans) {
		t.Errorf("Spans6 = %v, want %v", s, wantSpans)
	}

	// The last key before a Hi change.
	got = []U128{{0, 10}, {1, 0}}
	wantSpans = []Span[U128]{{U128{0, 10}, U128{0, math.MaxUint64}}}
	if s := Spans6(got); !slices.Equal(s, wantSpans) {
		t.Errorf("Spans6 = %v, want %v", s, wantSpans)
	}
}

func TestRank4(t *testing.T) {
	b := []uint32{10, 41, 50, 51}
	for x, want := range map[uint32]int{9: 0, 10: 1, 40: 1, 41: 2, 49: 2, 50: 3, 51: 4, max32: 4} {
		if got := Rank4(b, x); got != want {
			t.Errorf("Rank4(%d) = %d, want %d", x, got, want)
		}
	}
	if got := Rank4(nil, 5); got != 0 {
		t.Errorf("Rank4(nil, 5) = %d", got)
	}
}

func TestRank6(t *testing.T) {
	b := []U128{{0, 10}, {0, 41}, {2, 0}, {2, 1}}
	tests := []struct {
		x    U128
		want int
	}{
		{U128{0, 9}, 0},
		{U128{0, 10}, 1},
		{U128{0, 41}, 2},
		{U128{1, math.MaxUint64}, 2},
		{U128{2, 0}, 3},
		{U128{2, 1}, 4},
		{max128, 4},
	}
	for _, tt := range tests {
		if got := Rank6(b, tt.x); got != tt.want {
			t.Errorf("Rank6(%v) = %d, want %d", tt.x, got, tt.want)
		}
	}
}

func TestSpanQueries4(t *testing.T) {
	b := []uint32{10, 41, 50, 51}
	contains := []struct {
		from, to uint32
		want     bool
	}{{10, 40, true}, {10, 41, false}, {41, 49, false}, {50, 50, true}, {40, 50, false}}
	for _, tt := range contains {
		if got := NewJump4(b).ContainsSpan(tt.from, tt.to); got != tt.want {
			t.Errorf("ContainsSpan(%d, %d) = %v", tt.from, tt.to, got)
		}
	}
	overlaps := []struct {
		from, to uint32
		want     bool
	}{{41, 49, false}, {40, 45, true}, {0, 9, false}, {0, 10, true}, {0, max32, true}, {52, max32, false}}
	for _, tt := range overlaps {
		if got := NewJump4(b).OverlapsSpan(tt.from, tt.to); got != tt.want {
			t.Errorf("OverlapsSpan(%d, %d) = %v", tt.from, tt.to, got)
		}
	}
	if !NewJump4([]uint32{0}).ContainsSpan(0, max32) {
		t.Error("the full set must contain the full span")
	}
}

func TestSpanQueries6(t *testing.T) {
	b := []U128{{0, 10}, {1, 41}}
	if !NewJump6(b).ContainsSpan(U128{0, 10}, U128{1, 40}) {
		t.Error("ContainsSpan must be true for the exact range")
	}
	if NewJump6(b).ContainsSpan(U128{0, 10}, U128{1, 41}) {
		t.Error("ContainsSpan must be false one past the range")
	}
	if !NewJump6(b).OverlapsSpan(U128{1, 40}, max128) {
		t.Error("OverlapsSpan6 must be true at the last key of the range")
	}
	if NewJump6(b).OverlapsSpan(U128{1, 41}, max128) {
		t.Error("OverlapsSpan6 must be false after the range")
	}
}

func TestMerge4(t *testing.T) {
	a, b := []uint32{10, 41}, []uint32{30, 61}
	tests := []struct {
		name string
		a, b []uint32
		op   Op
		want []uint32
	}{
		{"union", a, b, Union, []uint32{10, 61}},
		{"intersect", a, b, Intersect, []uint32{30, 41}},
		{"subtract", a, b, Subtract, []uint32{10, 30}},
		{"subtract self", a, a, Subtract, nil},
		{"union nil", a, nil, Union, []uint32{10, 41}},
		{"intersect nil", a, nil, Intersect, nil},
		{"subtract from nil", nil, a, Subtract, nil},
		{"union open end", []uint32{0xFFFFFFF0}, []uint32{5, 9}, Union, []uint32{5, 9, 0xFFFFFFF0}},
		{
			"subtract from open end",
			[]uint32{100},
			[]uint32{200, 300},
			Subtract,
			[]uint32{100, 200, 300},
		},
		{"intersect open ends", []uint32{100}, []uint32{200}, Intersect, []uint32{200}},
		{"union adjacent", []uint32{10, 20}, []uint32{20, 30}, Union, []uint32{10, 30}},
		{"subtract middle", []uint32{10, 41}, []uint32{20, 30}, Subtract, []uint32{10, 20, 30, 41}},
	}
	for _, tt := range tests {
		got := Merge4(tt.a, tt.b, tt.op)
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}

	// The result must not share memory with an input.
	got := Merge4(a, nil, Union)
	got[0] = 99
	if a[0] != 10 {
		t.Error("Merge4 result aliases its input")
	}
}

func TestMerge6(t *testing.T) {
	a := []U128{{0, 10}, {1, 0}}
	b := []U128{{0, 20}, {2, 0}}
	if got, want := Merge6(a, b, Union), []U128{{0, 10}, {2, 0}}; !slices.Equal(got, want) {
		t.Errorf("union: got %v, want %v", got, want)
	}
	if got, want := Merge6(a, b, Intersect), []U128{{0, 20}, {1, 0}}; !slices.Equal(got, want) {
		t.Errorf("intersect: got %v, want %v", got, want)
	}
	if got, want := Merge6(a, b, Subtract), []U128{{0, 10}, {0, 20}}; !slices.Equal(got, want) {
		t.Errorf("subtract: got %v, want %v", got, want)
	}
}

func TestComplement4(t *testing.T) {
	tests := []struct{ in, want []uint32 }{
		{nil, []uint32{0}},
		{[]uint32{0}, nil},
		{[]uint32{10, 41}, []uint32{0, 10, 41}},
		{[]uint32{0, 10}, []uint32{10}},
	}
	for _, tt := range tests {
		if got := Complement4(tt.in); !slices.Equal(got, tt.want) {
			t.Errorf("Complement4(%v) = %v, want %v", tt.in, got, tt.want)
		}
	}

	in := []uint32{0, 10}
	got := Complement4(in)
	got[0] = 99
	if in[1] != 10 {
		t.Error("Complement4 result aliases its input")
	}
}

func TestComplement6(t *testing.T) {
	if got, want := Complement6(nil), []U128{{0, 0}}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := Complement6([]U128{{0, 0}}); len(got) != 0 {
		t.Errorf("got %v, want empty", got)
	}
	if got, want := Complement6([]U128{{0, 5}}), []U128{{0, 0}, {0, 5}}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestOverlaps4(t *testing.T) {
	tests := []struct {
		a, b []uint32
		want bool
	}{
		{[]uint32{10, 41}, []uint32{41, 50}, false},
		{[]uint32{10, 41}, []uint32{40, 50}, true},
		{[]uint32{10, 41}, nil, false},
		{nil, []uint32{10, 41}, false},
		{[]uint32{100}, []uint32{5, 9, 0xFFFFFFFF}, true},
		{[]uint32{10, 20, 30, 40}, []uint32{20, 30, 40, 50}, false},
	}
	for _, tt := range tests {
		if got := Overlaps4(tt.a, tt.b); got != tt.want {
			t.Errorf("Overlaps4(%v, %v) = %v", tt.a, tt.b, got)
		}
		if got := Overlaps4(tt.b, tt.a); got != tt.want {
			t.Errorf("Overlaps4(%v, %v) = %v", tt.b, tt.a, got)
		}
	}
}

func TestOverlaps6(t *testing.T) {
	a := []U128{{0, 10}, {1, 0}}
	if Overlaps6(a, []U128{{1, 0}, {2, 0}}) {
		t.Error("adjacent ranges must not overlap")
	}
	if !Overlaps6(a, []U128{{0, math.MaxUint64}}) {
		t.Error("ranges that share one key must overlap")
	}
}

func TestContainsA4(t *testing.T) {
	testContains4(t, func(b []uint32) func(uint32) bool {
		return func(x uint32) bool { return Contains4(b, x) }
	})
}

func TestContainsA6(t *testing.T) {
	testContains6(t, func(b []U128) func(U128) bool {
		return func(x U128) bool { return Contains6(b, x) }
	})
}

func TestContainsJump4(t *testing.T) {
	testContains4(t, func(b []uint32) func(uint32) bool {
		j := NewJump4(b)
		return func(x uint32) bool {
			// The range queries need the count, not only its parity.
			if got, want := j.Rank(x), Rank4(b, x); got != want {
				t.Errorf("Rank(%v) = %d, want %d", x, got, want)
			}
			return j.Contains(x)
		}
	})
}

func TestContainsJump6(t *testing.T) {
	testContains6(t, func(b []U128) func(U128) bool {
		j := NewJump6(b)
		return func(x U128) bool {
			// The range queries need the count, not only its parity.
			if got, want := j.Rank(x), Rank6(b, x); got != want {
				t.Errorf("Rank(%v) = %d, want %d", x, got, want)
			}
			return j.Contains(x)
		}
	})
}

func TestJump4Pages(t *testing.T) {
	// Leave the first two /16s empty, then put 255 boundaries in every
	// other /16. The intervening /16s alternate between full and empty.
	// The last range stays open.
	b := make([]uint32, 1<<17+1)
	for i := range b {
		b[i] = uint32(i/255+1)<<17 | uint32(i%255)<<8
	}
	if NewJump4(b[:1<<17-2]).pages != nil {
		t.Fatal("made pages for fewer than 131,072 boundaries")
	}
	j := NewJump4(b)
	if j.pages == nil {
		t.Fatal("no pages for a large set of /24s")
	}
	check := func(x uint32) {
		r := Rank4(b, x)
		if j.Contains(x) != (r&1 == 1) || j.Rank(x) != r {
			t.Fatalf("wrong membership or rank for %#x, want rank %d", x, r)
		}
	}
	check(0)
	check(1 << 16)
	for _, x := range b {
		check(x - 1)
		check(x)
		check(x + 255)
	}
	check(max32)

	// An unaligned boundary affects only its own /16.
	b = slices.Clone(b)
	b[len(b)-1]++
	j = NewJump4(b)
	if j.pages == nil {
		t.Fatal("one unaligned boundary disabled the bitmap")
	}
	check(b[len(b)-1] - 1)
	check(b[len(b)-1])
}

func TestJump4PageLimit(t *testing.T) {
	// Use every page index, including 65535.
	b := make([]uint32, 8<<16)
	for i := range b {
		b[i] = uint32(i) << 13
	}
	j := NewJump4(b)
	if j.pages == nil {
		t.Fatal("no pages for eight boundaries per /16")
	}
	if j.Rank(max32) != len(b) || !j.Contains(b[len(b)-2]) {
		t.Fatal("wrong membership or rank in the last /16")
	}
	// With half as many boundaries in the same space, use the jump table.
	sparse := make([]uint32, len(b)/2)
	for i := range sparse {
		sparse[i] = b[2*i]
	}
	if NewJump4(sparse).pages != nil {
		t.Fatal("made pages for a sparse set")
	}
	if n := testing.AllocsPerRun(3, func() { newPages4(sparse) }); n != 0 {
		t.Errorf("newPages4 allocations for a sparse set = %v, want 0", n)
	}
}

func TestJump6EmptyChildBucket(t *testing.T) {
	// The boundary at zero gives the child table for Hi == 1 a starting
	// rank of 1. Leave a gap before the last boundary in that table.
	const n = 1 << 16
	b := make([]U128, n+2)
	for i := 1; i < n; i++ {
		b[i] = U128{Hi: 1, Lo: uint64(i)}
	}
	b[n] = U128{Hi: 1, Lo: 4 * n}
	b[n+1] = U128{Hi: 2}

	j := NewJump6(b)
	x := U128{Hi: 1, Lo: n}
	if child := j.child(uint(j.index(x))); child == nil || !child.skipEmpty {
		t.Fatal("expected a child table that skips empty buckets")
	}
	if got := j.Rank(x); got != n {
		t.Errorf("Rank(%v) = %d, want %d", x, got, n)
	}
	if j.Contains(x) {
		t.Errorf("Contains(%v) = true, want false", x)
	}
}

func TestJump6Occupied(t *testing.T) {
	b := make([]U128, 0, 1<<16+3)
	for i := range 1 << 16 {
		b = append(b, U128{Hi: 1 << 50, Lo: uint64(2 * i)})
	}
	// Keep all ranges closed so the size alone rules out the filter.
	if NewJump6(b[:1<<14-2]).occupied != nil {
		t.Fatal("made an occupancy table for fewer than 16,384 boundaries")
	}
	if NewJump6(b).skipEmpty {
		t.Fatal("enabled the empty bucket check in a full table")
	}
	// Cross two /14 boundaries and leave the last range open.
	b = append(b, U128{Hi: 2 << 50, Lo: 1}, U128{Hi: 4 << 50, Lo: 5}, U128{Hi: 0xfff0 << 48})
	j := NewJump6(b)
	if j.occupied == nil {
		t.Fatal("no occupancy table for a sparse IPv6 set")
	}
	for h := range uint64(1 << 14) {
		for _, lo := range []uint64{0, 1, 4, 5, math.MaxUint64} {
			x := U128{Hi: h << 50, Lo: lo}
			if got, want := j.Rank(x), Rank6(b, x); got != want {
				t.Fatalf("Rank(%v) = %d, want %d", x, got, want)
			}
			if j.Contains(x) != Contains6(b, x) {
				t.Fatalf("wrong membership for %v", x)
			}
		}
	}
	// An open range across most of the address space makes the filter useless.
	dense := b[:len(b)-2]
	if NewJump6(dense).occupied != nil {
		t.Fatal("kept the occupancy table for a dense IPv6 set")
	}
	if n := testing.AllocsPerRun(3, func() { occupied6(dense) }); n != 0 {
		t.Errorf("occupied6 allocations for a dense set = %v, want 0", n)
	}
}

func TestKey6NoZone(t *testing.T) {
	want := U128{Hi: 0x20010db800000000, Lo: 1}
	if k, ok := Key6NoZone(netip.MustParseAddr("2001:db8::1")); !ok || k != want {
		t.Errorf("Key6NoZone(2001:db8::1) = %v, %v", k, ok)
	}
	mapped := U128{Lo: 0xffff0a000001}
	if k, ok := Key6NoZone(netip.MustParseAddr("::ffff:10.0.0.1")); !ok || k != mapped {
		t.Errorf("Key6NoZone(::ffff:10.0.0.1) = %v, %v", k, ok)
	}
	for _, s := range []string{"fe80::1%eth0", "fe80::1%a-very-long-zone-name", "10.0.0.1"} {
		if _, ok := Key6NoZone(netip.MustParseAddr(s)); ok {
			t.Errorf("Key6NoZone(%s) must not be ok", s)
		}
	}
	if _, ok := Key6NoZone(netip.Addr{}); ok {
		t.Error("Key6NoZone of the zero Addr must not be ok")
	}
}

// The "clusters" case of testContains4 must use child tables in many words
// of the bitmap, or that case does not test the bitmap.
func TestJumpChildrenSpanWords(t *testing.T) {
	j := NewJump4(FromSpans4(clusterSpans4()))
	words := 0
	for _, w := range j.kids.bits {
		if w != 0 {
			words++
		}
	}
	if len(j.kids.tables) < 100 || words < 40 {
		t.Errorf(
			"got %d children in %d words, want at least 100 children in 40 words",
			len(j.kids.tables),
			words,
		)
	}
}

// An empty array and no array give the same table, so that two equal sets
// are also equal for reflect.DeepEqual.
func TestJumpOfEmptyArray(t *testing.T) {
	if !reflect.DeepEqual(NewJump4([]uint32{}), NewJump4(nil)) ||
		NewJump4([]uint32{}).Bounds() != nil {
		t.Error("the IPv4 table keeps an empty array")
	}
	if !reflect.DeepEqual(NewJump6([]U128{}), NewJump6(nil)) || NewJump6([]U128{}).Bounds() != nil {
		t.Error("the IPv6 table keeps an empty array")
	}
	if NewJump4(nil).Contains(0) || NewJump6(nil).Contains(U128{}) {
		t.Error("an empty table contains a key")
	}
}

// A merge result can be far shorter than its inputs. It must not keep their
// capacity.
func TestResultsHaveNoUnusedCapacity(t *testing.T) {
	big := make([]uint32, 0, 2000)
	for i := range uint32(2000) {
		big = append(big, 10*i)
	}
	got := Merge4(big, []uint32{25, 27}, Intersect)
	if want := []uint32{25, 27}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if cap(got) > 2*len(got) {
		t.Errorf("Merge4: cap %d for %d boundaries", cap(got), len(got))
	}

	spans := make([]Span[uint32], 1000)
	for i := range spans {
		spans[i] = Span[uint32]{uint32(i), uint32(i)}
	}
	got = FromSpans4(spans)
	if cap(got) > 2*len(got) {
		t.Errorf("FromSpans4: cap %d for %d boundaries", cap(got), len(got))
	}
}

func TestKey6PanicsOnIPv4(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("Key6 of an IPv4 address must panic")
		}
	}()
	Key6(netip.MustParseAddr("10.0.0.1"))
}

func TestMergePanicsOnUnknownOp(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("Merge4 with an unknown Op must panic")
		}
	}()
	Merge4([]uint32{1, 2}, []uint32{3, 4}, Op(3))
}

// A set can be made so that every table has one bucket with almost all
// keys. The tables must stop nesting, or a lookup walks one table for each
// few bits of the key.
func TestJumpDepthLimit(t *testing.T) {
	b := nestedKeys()
	if !slices.IsSortedFunc(b, U128.Compare) {
		t.Fatal("the keys must be sorted")
	}
	if got := depth6(NewJump6(b)); got > maxDepth {
		t.Errorf("the IPv6 tables nest %d deep, want at most %d", got, maxDepth)
	}

	// 200 low keys, and one key below each power of 2 above them. The
	// bucket of the low keys holds almost all keys at every level.
	var b4 []uint32
	for i := range uint32(200) {
		b4 = append(b4, 2*i)
	}
	for w := 10; w <= 32; w++ {
		b4 = append(b4, uint32(1<<w-2))
	}
	if got := depth4(NewJump4(b4)); got > maxDepth {
		t.Errorf("the IPv4 tables nest %d deep, want at most %d", got, maxDepth)
	}
}

// Rank6 has one search for short arrays and one for long arrays. This test
// checks both against a count over the whole array, at lengths on each
// side of the limit.
func TestRank6BothSearches(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 8))
	for _, n := range []int{0, 1, 2, 3, 63, 64, branchFreeMax6 - 1, branchFreeMax6, branchFreeMax6 + 1, 3 * branchFreeMax6} {
		b := make([]U128, n)
		for i := range b {
			b[i] = U128{rng.Uint64N(8), rng.Uint64()}
		}
		slices.SortFunc(b, U128.Compare)
		b = slices.Compact(b)
		probes := []U128{{}, max128}
		for _, k := range b {
			probes = append(probes, k, U128{k.Hi, k.Lo + 1}, U128{k.Hi, k.Lo - 1})
		}
		for _, x := range probes {
			want := 0
			for _, k := range b {
				if k.Compare(x) <= 0 {
					want++
				}
			}
			if got := Rank6(b, x); got != want {
				t.Fatalf("n=%d: Rank6(%v) = %d, want %d", n, x, got, want)
			}
		}
	}
}

// testContains4 checks contains against a linear scan for a fixed list of
// boundary arrays. For each array it probes every boundary, both neighbors
// of every boundary, 0, and the highest key.
func testContains4(t *testing.T, build func(b []uint32) (contains func(uint32) bool)) {
	t.Helper()
	rng := rand.New(rand.NewPCG(1, 2))

	spread := make([]Span[uint32], 1000)
	for i := range spread {
		from := rng.Uint32()
		spread[i] = Span[uint32]{from, from + min(rng.Uint32N(1<<16), max32-from)}
	}
	dense := make([]Span[uint32], 1000)
	for i := range dense {
		from := 0x0A0B0000 + rng.Uint32N(1<<16)
		dense[i] = Span[uint32]{from, from + rng.Uint32N(8)}
	}

	cases := map[string][]uint32{
		"clusters":       FromSpans4(clusterSpans4()),
		"empty":          nil,
		"all":            {0},
		"one range":      {10, 41},
		"open end":       {0xFFFFFFF0},
		"single address": {7, 8},
		"highest only":   {max32},
		"spread":         FromSpans4(spread),
		"dense":          FromSpans4(dense),
	}
	for name, b := range cases {
		contains := build(b)
		probes := []uint32{0, max32}
		for _, k := range b {
			probes = append(probes, k-1, k, k+1)
		}
		for _, x := range probes {
			want := false
			for _, k := range b {
				if k <= x {
					want = !want
				}
			}
			if got := contains(x); got != want {
				t.Fatalf("%s: contains(%#x) = %v, want %v", name, x, got, want)
			}
		}
	}
}

func testContains6(t *testing.T, build func(b []U128) (contains func(U128) bool)) {
	t.Helper()
	rng := rand.New(rand.NewPCG(3, 4))

	spread := make([]Span[U128], 1000)
	for i := range spread {
		hi := rng.Uint64()
		spread[i] = Span[U128]{U128{hi, rng.Uint64()}, U128{hi, math.MaxUint64}}
	}
	dense := make([]Span[U128], 1000)
	for i := range dense {
		lo := rng.Uint64N(1 << 20)
		dense[i] = Span[U128]{
			U128{0x20010db800000000, lo},
			U128{0x20010db800000000, lo + rng.Uint64N(8)},
		}
	}

	// 100 single addresses that differ only in the lowest 8 bits.
	sameTopBits := make([]Span[U128], 0, 100)
	for lo := uint64(0); lo < 200; lo += 2 {
		k := U128{0x20010db800000000, lo}
		sameTopBits = append(sameTopBits, Span[U128]{k, k})
	}

	// The keys share 60 bits, so the index bits of the table are the low
	// 4 bits of the high word and the top bits of the low word.
	acrossWords := make([]Span[U128], 1000)
	for i := range acrossWords {
		k := U128{0x20010db800000000 | rng.Uint64N(16), rng.Uint64()}
		acrossWords[i] = Span[U128]{k, k}
	}

	var clusters []Span[U128]
	for range 150 {
		hi := rng.Uint64()
		for i := range uint64(40) {
			k := U128{hi, 3 * i}
			clusters = append(clusters, Span[U128]{k, k})
		}
	}

	cases := map[string][]U128{
		"clusters":     FromSpans6(clusters),
		"nested":       nestedKeys(),
		"empty":        nil,
		"all":          {{0, 0}},
		"one range":    {{0, 10}, {0, 41}},
		"open end":     {{math.MaxUint64, 5}},
		"across hi":    {{0, math.MaxUint64}, {1, 1}},
		"across words": FromSpans6(acrossWords),
		"highest only": {max128},
		"spread":       FromSpans6(spread),
		"dense":        FromSpans6(dense),
		// Many ranges in one small network plus ranges spread over the
		// space. One jump table cannot spread both.
		"spread and dense": FromSpans6(slices.Concat(spread, dense)),
		"one bucket":       FromSpans6(sameTopBits),
	}
	for name, b := range cases {
		contains := build(b)
		probes := []U128{{0, 0}, max128}
		for _, k := range b {
			prev := U128{k.Hi, k.Lo - 1}
			if k.Lo == 0 {
				prev.Hi--
			}
			next := U128{k.Hi, k.Lo + 1}
			if next.Lo == 0 {
				next.Hi++
			}
			probes = append(probes, prev, k, next)
		}
		for _, x := range probes {
			want := false
			for _, k := range b {
				if k.Compare(x) <= 0 {
					want = !want
				}
			}
			if got := contains(x); got != want {
				t.Fatalf("%s: contains(%v) = %v, want %v", name, x, got, want)
			}
		}
	}
}

// clusterSpans4 returns 150 clusters of 40 single addresses each. Each
// cluster needs a jump table of its own, and the clusters land in many
// words of the bitmap that records which buckets have one.
func clusterSpans4() []Span[uint32] {
	rng := rand.New(rand.NewPCG(5, 6))
	var clusters []Span[uint32]
	for range 150 {
		base := rng.Uint32() >> 1
		for i := range uint32(40) {
			clusters = append(clusters, Span[uint32]{base + 3*i, base + 3*i})
		}
	}
	return clusters
}

// nestedKeys returns boundaries that make each jump table hold one key
// alone and all other keys in one bucket. Without a limit, the tables nest
// until the key has no bits left.
func nestedKeys() []U128 {
	const n = 200
	tableBits := 7
	var b []U128
	for i := range uint64(n) {
		b = append(b, U128{Lo: 2 * i})
	}
	for w := 128 - tableBits*17; w <= 128; w += tableBits {
		k := U128{Lo: ^uint64(0) - 1}
		switch {
		case w < 64:
			k.Lo = 1<<w - 2
		case w > 64 && w < 128:
			k.Hi = 1<<(w-64) - 1
		case w == 128:
			k.Hi = ^uint64(0)
		default:
			// At 64 bits the key is the one from the start.
		}
		if w != 64 {
			b = append(b, k)
		}
	}
	return b
}

func depth4(j *Jump4) int {
	if j.kids == nil {
		return 1
	}
	deepest := 0
	for i := range j.kids.tables {
		deepest = max(deepest, depth4(&j.kids.tables[i]))
	}
	return 1 + deepest
}

func depth6(j *Jump6) int {
	if j.kids == nil {
		return 1
	}
	deepest := 0
	for i := range j.kids.tables {
		deepest = max(deepest, depth6(&j.kids.tables[i]))
	}
	return 1 + deepest
}
