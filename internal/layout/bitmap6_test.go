package layout

import (
	"math/rand/v2"
	"slices"
	"testing"
)

func TestJump6Bitmap(t *testing.T) {
	rng := rand.New(rand.NewPCG(77, 91))
	for id := range 4 {
		var b []U128
		// Include empty /16s, /32s with one to four changes and many dense /40s.
		for i := range 1550 {
			key := uint64(0x2000+2*(i%3))<<48 | uint64(i)<<32
			n := 1 + i%5
			if i%4 == 0 {
				n = 120
			}
			for j := range n {
				suffix := uint64(j * 8)
				if i%2 == 0 {
					suffix = 65535 - suffix
				}
				b = append(b, U128{Hi: key | suffix<<16})
			}
		}
		if id&1 != 0 {
			b = append(b, U128{Hi: 0x2009 << 48})
		}
		if id&2 != 0 {
			b = append(
				b,
				U128{},
				U128{Lo: 1},
				U128{Hi: 0x2000000000000001},
				U128{Hi: 0x2000000000000001, Lo: 1},
				max128,
			)
			b[0] = U128{Hi: 0x20000000ffff0000, Lo: 1}
			for i := range 80 {
				b = append(
					b,
					U128{
						Hi: uint64(0x2001)<<48 | uint64(i)<<32 | rng.Uint64()&0xffffffff,
						Lo: rng.Uint64(),
					},
				)
			}
		}
		slices.SortFunc(b, U128.Compare)
		b = slices.Compact(b)
		j := NewJump6(b)
		if !j.Equal(NewJump6(slices.Clone(b))) || j.Equal(NewJump6(b[1:])) ||
			j.Equal(NewJump6(b[:len(b)-1])) ||
			j.Equal(NewJump6(nil)) {
			t.Fatal("equality mismatch")
		}
		if j.bitmap == nil {
			t.Fatalf("case %d failed to reach the bitmap", id)
		}
		if !slices.Equal(j.Bounds(), b) {
			t.Fatal("boundaries changed")
		}
		check := func(x, y U128) {
			if x.Compare(y) > 0 {
				x, y = y, x
			}
			a, z := Rank6(b, x), Rank6(b, y)
			if j.Rank(x) != a || j.Rank(y) != z {
				t.Fatal("rank mismatch")
			}
			if j.Contains(x) != (a%2 == 1) || j.Contains(y) != (z%2 == 1) {
				t.Fatalf("membership at %v, %v", x, y)
			}
			if j.ContainsSpan(x, y) != (a%2 == 1 && a == z) ||
				j.OverlapsSpan(x, y) != (a%2 == 1 || a < z) {
				t.Fatalf("span %v to %v", x, y)
			}
		}
		for i, k := range b {
			if k != (U128{}) {
				check(ops6.prev(k), k)
			}
			if y, ok := ops6.next(k); ok {
				check(k, y)
			}
			if i > 0 {
				check(b[i-1], k)
			}
		}
		for range 1000 {
			x := U128{Hi: uint64(0x2000)<<48 | rng.Uint64()&0x0007ffffffffffff, Lo: rng.Uint64()}
			check(x, b[rng.IntN(len(b))])
		}
	}
}

func TestJump6BitmapLimits(t *testing.T) {
	b := make([]U128, 1<<15)
	for i := range b {
		b[i].Hi = uint64(i/4096)<<32 | uint64(i%4096)<<16
	}
	if NewJump6(b[:len(b)-1]).bitmap != nil {
		t.Fatal("built an IPv6 bitmap below the minimum size")
	}
	for i := range len(b) / 4 {
		b[i].Lo = 1
	}
	if NewJump6(b).bitmap == nil {
		t.Fatal("discarded a dense bitmap at the limit for fine boundaries")
	}
	b[len(b)/4].Lo = 1
	if NewJump6(b).bitmap != nil {
		t.Fatal("built a bitmap with too many fine boundaries")
	}
	// One boundary per /24 would require a 72-byte page for every key.
	for i := range b {
		b[i] = U128{Hi: uint64(i) << 40}
	}
	if NewJump6(b).bitmap != nil {
		t.Fatal("built a bitmap for sparse /24s")
	}
}

func TestJump6MixedRoutes(t *testing.T) {
	// The /8 and 10,000 disjoint /64s are far from the first two /32s.
	var b []U128
	for i := range 1 << 16 {
		b = append(b, U128{Hi: 0x2001000000000000 | uint64(i)<<17})
	}
	b = append(b, U128{Hi: 0xfd00 << 48}, U128{Hi: 0xfe00 << 48})
	if NewJump6(b).bitmap == nil {
		t.Fatal("one distant prefix disabled the bitmap")
	}
	for i := range 10_000 {
		k := uint64(0xfe80000100000001) + uint64(i)*3
		b = append(b, U128{Hi: k}, U128{Hi: k + 1})
	}
	j := NewJump6(b)
	if j.bitmap == nil || j.bitmap.fineIndex == nil {
		t.Fatal("missing bitmap or index for the /64s")
	}
	if len(j.bitmap.starts) != 5 {
		t.Fatal("expected one offset per populated /16 and one end offset")
	}
	if !slices.Equal(j.Bounds(), b) {
		t.Fatal("mixed routes changed during export")
	}
	for i, x := range b {
		if j.Rank(x) != i+1 || j.Contains(x) != (i%2 == 0) {
			t.Fatalf("wrong rank or membership at %v", x)
		}
		// Only the /48s with internal routes can change membership before y.
		y := U128{Hi: x.Hi | 0xffff, Lo: ^uint64(0)}
		end := Rank6(b, y)
		if j.ContainsSpan(x, y) != (i%2 == 0 && end == i+1) ||
			j.OverlapsSpan(x, y) != (i%2 == 0 || end > i+1) {
			t.Fatalf("wrong span result from %v through %v", x, y)
		}
	}
	for _, i := range []int{100, len(b) - 3} {
		changed := slices.Clone(b)
		if i == 100 {
			changed[i].Hi -= 1 << 16
		} else {
			changed[i].Lo++
		}
		if j.Equal(NewJump6(changed)) {
			t.Fatalf("ignored changed boundary %d", i)
		}
	}
	// With every key in one /32, one interior /128 forces exact searches.
	packed := slices.Clone(b[:1<<16])
	packed = packed[:1<<15]
	packed[1].Lo = 1
	if NewJump6(packed).bitmap != nil {
		t.Fatal("used the bitmap when every lookup in the /32 needs rank")
	}
}

func TestJump6SparseRows(t *testing.T) {
	// The leading and trailing rows have only fine keys. The first gap
	// is full and the last gap is empty.
	b := []U128{{Hi: 1 << 48, Lo: 1}}
	for i := range 1<<15 + 1 {
		b = append(b, U128{Hi: 0x2001<<48 | uint64(i)<<16})
	}
	b = append(b, U128{Hi: 0xfd00 << 48, Lo: 1})
	j := NewJump6(b)
	if j.bitmap == nil || !slices.Equal(j.Bounds(), b) {
		t.Fatal("failed to reconstruct sparse IPv6 rows")
	}
	for _, h := range []uint64{0, 1, 2, 0x2000, 0x2001, 0x2002, 0xfcff, 0xfd00, 0xffff} {
		for _, low := range []uint64{0, 1, 2} {
			x := U128{Hi: h << 48, Lo: low}
			if j.Rank(x) != Rank6(b, x) || j.Contains(x) != Contains6(b, x) {
				t.Fatalf("wrong rank or membership at %v", x)
			}
		}
	}
	// Moving a row changes the set even if every offset stays the same.
	moved := slices.Clone(b)
	for i := 1; i < len(moved)-1; i++ {
		moved[i].Hi += 1 << 48
	}
	if j.Equal(NewJump6(moved)) {
		t.Fatal("ignored a different /16 with identical offsets")
	}
}

func TestJump6PageLimit(t *testing.T) {
	for _, n := range []int{65_534, 65_535} {
		k := make([]U128, 6*n)
		for i := range k {
			k[i].Hi = uint64(i/6)<<40 | uint64(i%6)<<32
		}
		j := NewJump6(k)
		if (j.bitmap != nil) != (n == 65_534) {
			t.Fatal("wrong layout", n)
		}
		if !j.Contains(k[6*n-6]) || j.Contains(k[len(k)-1]) || !slices.Equal(k, j.Bounds()) {
			t.Fatal("wrong result", n)
		}
	}
}

func TestJump6ExactAlignedKeys(t *testing.T) {
	const (
		site    = uint64(0xfd12345680000000) // the /48 of the hosts
		aligned = 100
	)
	// Put aligned boundaries of the same /32 below, around, and above the
	// hosts. The first case has none.
	for _, tt := range []struct {
		name string
		base uint64
		n    int
	}{
		{"none", 0, 0},
		{"below", site - 0x1000<<16, aligned},
		{"odd count below", site - 0x1000<<16, aligned + 1},
		{"around", site - aligned<<16, aligned},
		{"above", site + 0x1000<<16, aligned},
	} {
		// A short list has no index. A long one does.
		for _, hosts := range []int{8, 1000} {
			var b []U128
			for i := range 1 << 16 {
				b = append(b, U128{Hi: 0x2001<<48 | uint64(i)<<17})
			}
			// Another exact /32 comes first in the same /16.
			b = append(b, U128{Hi: 0xfd12000000010000}, U128{Hi: 0xfd12000000010000, Lo: 1})
			for i := range hosts {
				b = append(
					b,
					U128{Hi: site | 1, Lo: uint64(i)*4 + 1},
					U128{Hi: site | 1, Lo: uint64(i)*4 + 3},
				)
			}
			for i := range tt.n {
				b = append(b, U128{Hi: tt.base + uint64(i)<<17})
			}
			slices.SortFunc(b, U128.Compare)

			j := NewJump6(b)
			if j.bitmap == nil || len(j.bitmap.exact) != 2 ||
				(j.bitmap.fineIndex != nil) != (hosts == 1000) {
				t.Fatalf("%s: wrong layout for %d hosts", tt.name, hosts)
			}
			if !slices.Equal(j.Bounds(), b) {
				t.Fatalf("%s: boundaries changed during export", tt.name)
			}
			for _, k := range b[1<<16:] {
				next, _ := ops6.next(k)
				for _, x := range []U128{ops6.prev(k), k, next} {
					if j.Contains(x) != Contains6(b, x) || j.Rank(x) != Rank6(b, x) {
						t.Fatalf(
							"%s: wrong membership or rank at %x with %d hosts",
							tt.name,
							x,
							hosts,
						)
					}
				}
			}
		}
	}
}
