package layout

import (
	"fmt"
	"math/bits"
	"math/rand/v2"
	"testing"
)

var floorSink int

// BenchmarkWindowSize measures a one-level jump table lookup for several
// table sizes and window lengths.
func BenchmarkWindowSize(b *testing.B) {
	for _, n := range []int{1000, 100_000, 1_000_000} {
		rng := rand.New(rand.NewPCG(1, 2))
		spans := make([]Span[uint32], n)
		for i := range spans {
			k := rng.Uint32()
			spans[i] = Span[uint32]{k, k}
		}
		bounds := FromSpans4(spans)
		q := make([]uint32, 1<<16)
		for i := range q {
			q[i] = rng.Uint32()
		}
		for _, cfg := range []struct{ bucketBits, window int }{
			{2, 16}, {2, 8}, {1, 8}, {1, 4}, {0, 4}, {0, 2}, {-1, 2},
		} {
			tableBits := min(max(bits.Len(uint(len(bounds)))-cfg.bucketBits, 0), 24)
			shift := 32 - tableBits
			offsets := make([]uint32, 1<<tableBits+1)
			for _, k := range bounds {
				offsets[k>>shift+1]++
			}
			for h := 1; h < len(offsets); h++ {
				offsets[h] += offsets[h-1]
			}
			w := cfg.window
			b.Run(
				fmt.Sprintf("n=%d/bucketBits=%d/window=%d", n, cfg.bucketBits, w),
				func(b *testing.B) {
					for b.Loop() {
						s := 0
						for _, x := range q {
							h := x >> shift
							lo, hi := int(offsets[h]), int(offsets[h+1])
							if hi-lo > w || lo+w > len(bounds) {
								s += lo + Rank4(bounds[lo:hi], x)
								continue
							}
							above := 0
							for _, k := range bounds[lo : lo+w] {
								above += int((uint64(x) - uint64(k)) >> 63)
							}
							s += lo + w - above
						}
						floorSink += s
					}
					b.ReportMetric(
						float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(len(q)),
						"ns/lookup",
					)
				},
			)
		}
	}
}
