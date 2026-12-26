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
