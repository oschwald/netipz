package layout

import (
	"cmp"
	"math/rand/v2"
	"slices"
	"testing"
)

func TestFromSpans4Large(t *testing.T) {
	r := rand.New(rand.NewPCG(29, 42))
	for _, mask := range []uint32{0, 0xff00, 0xff00ff, 0xffffff00, 0xffffffff} {
		for _, n := range []int{65535, 65536, 100003} {
			spans := make([]Span[uint32], n)
			for i := range spans {
				k := r.Uint32() & mask
				spans[i] = Span[uint32]{k, k | uint32(i%19)}
			}
			spans[0] = Span[uint32]{mask, mask}
			ref := slices.Clone(spans)
			compare := func(a, b Span[uint32]) int { return cmp.Compare(a.From, b.From) }
			slices.SortFunc(ref, compare)
			want := fromSortedSpans(ref, &ops4)
			got := FromSpans4(spans)
			if !slices.IsSortedFunc(spans, compare) || !slices.Equal(got, want) {
				t.Fatalf("sort mismatch for %x, %d", mask, n)
			}
		}
	}
}

func BenchmarkFromSpans4(b *testing.B) {
	for _, name := range []string{"Sorted", "Reverse", "OneExtra", "Aligned", "Random", "Repeated"} {
		b.Run(name, func(b *testing.B) {
			r := rand.New(rand.NewPCG(29, 42))
			const n = 1 << 18
			a := make([]Span[uint32], n)
			tmp := make([]Span[uint32], n)
			for i := range a {
				k := r.Uint32()
				switch name {
				case "Sorted", "OneExtra":
					k = uint32(i) * 256
				case "Reverse":
					k = uint32(n-i) * 256
				case "Aligned":
					k &= 0xffffff00
				case "Repeated":
					k &= 255
				default:
					// Leave the random address unchanged.
				}
				a[i] = Span[uint32]{k, k}
			}
			if name == "OneExtra" {
				a[n-1] = Span[uint32]{7, 7}
			}
			for b.Loop() {
				copy(tmp, a)
				FromSpans4(tmp)
			}
		})
	}
}
