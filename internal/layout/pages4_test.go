package layout

import (
	"slices"
	"testing"
)

func TestJump4MixedPages(t *testing.T) {
	for _, all := range []bool{false, true} {
		var b []uint32
		for h := range 1 << 16 {
			base := uint32(h) << 16
			if all {
				for i := range 8 {
					b = append(b, base+uint32(i)<<13)
				}
			} else if h > 20 && h < 2200 && h%3 == 0 {
				for i := range 255 {
					b = append(b, base+uint32(i)<<8)
				}
			}
			switch h {
			case 0, 21, 987, 65535:
				b = append(b, base+1, base+255, base+65535)
			case 1000:
				for i := range 29 {
					b = append(b, base+uint32(i*100)+3)
				}
			default:
				continue
			}
		}
		slices.Sort(b)
		j := NewJump4(b)
		if !slices.Equal(b, j.Bounds()) {
			t.Fatal("incorrectly reconstructed IPv4 boundaries")
		}
		if !j.Equal(NewJump4(slices.Clone(b))) || j.Equal(NewJump4(b[1:])) ||
			j.Equal(NewJump4(b[:len(b)-1])) ||
			j.Equal(NewJump4(nil)) {
			t.Fatal("equality mismatch")
		}
		if j.pages == nil || len(j.pages.exceptions) != 5 {
			t.Fatal("missing mixed pages")
		}
		check := func(x uint32) {
			want := Rank4(b, x)
			if j.Rank(x) != want || j.Contains(x) != (want%2 != 0) {
				t.Fatalf("%x rank %d want %d", x, j.Rank(x), want)
			}
			for _, to := range []uint32{x, x | 255, x | 8191, x | 65535} {
				end := Rank4(b, to)
				if j.ContainsSpan(x, to) != (want%2 != 0 && end == want) ||
					j.OverlapsSpan(x, to) != (want%2 != 0 || end > want) {
					t.Fatalf("span %x-%x failed", x, to)
				}
			}
		}
		for _, x := range b {
			check(x - 1)
			check(x)
			check(x + 1)
		}
		for h := range 1 << 16 {
			check(uint32(h) << 16)
		}
		for i := range b {
			b[i] |= 1
		}
		b = slices.Compact(b)
		if NewJump4(b).pages != nil {
			t.Fatal("too many unaligned blocks still got pages")
		}
	}
}

func TestJump4ExceptionBudget(t *testing.T) {
	// Eight boundaries per /16, followed by 1,000 hosts in separate /16s.
	// The hosts need exact keys but no bitmap pages.
	b := make([]uint32, 0, 1<<17+2000)
	for i := range 1 << 17 {
		b = append(b, uint32(i)<<13)
	}
	for i := range 1000 {
		host := uint32(1<<14+i)<<16 | 1
		b = append(b, host, host+1)
	}
	j := NewJump4(b)
	if j.pages == nil || len(j.pages.exceptions) != 1000 {
		t.Fatal("lost the bitmap after adding 1,000 hosts")
	}
	for i, x := range b {
		if j.Rank(x) != i+1 || j.Contains(x) != (i%2 == 0) {
			t.Fatalf("wrong rank or membership at %#x", x)
		}
	}
	// Shift an interior boundary without changing the number of keys.
	for _, i := range []int{1, len(b) - 3} {
		changed := slices.Clone(b)
		if i == 1 {
			changed[i] += 256
		} else {
			changed[i]++
		}
		if j.Equal(NewJump4(changed)) {
			t.Fatalf("ignored changed boundary %d", i)
		}
	}

	// One unaligned boundary in each populated /16 moves every key to
	// the exact search, even though fewer than 1% of keys are unaligned.
	dense := make([]uint32, 1<<17)
	for i := range dense {
		dense[i] = uint32(i) << 8
		if i%256 == 0 {
			dense[i]++
		}
	}
	if NewJump4(dense).pages != nil {
		t.Fatal("built a bitmap with no aligned blocks")
	}
}

func TestJump4IndexedExceptions(t *testing.T) {
	// One fine boundary in every eighth /16 puts exactly one eighth
	// of the keys in the shared jump table.
	b := make([]uint32, 1<<17)
	for i := range b {
		b[i] = uint32(i) << 10
		if i%(8*64) == 0 {
			b[i]++
		}
	}
	j := NewJump4(b)
	if j.pages == nil || j.pages.specialIndex == nil {
		t.Fatal("missing bitmap or index for the exceptional /16s")
	}
	if !slices.Equal(j.Bounds(), b) {
		t.Fatal("mixed routes changed during export")
	}
	for i, x := range b {
		if j.Rank(x-1) != i || j.Rank(x) != i+1 || j.Contains(x) != (i%2 == 0) {
			t.Fatalf("wrong rank or membership at %#x", x)
		}
	}
	b[64]++
	if NewJump4(b).pages != nil {
		t.Fatal("built a bitmap over the limit for exact keys")
	}
}
