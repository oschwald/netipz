package gen

import (
	"net/netip"
	"slices"
	"testing"

	"go4.org/netipx"
)

var (
	allShapes   = []Shape{Singles, BGP, Unaligned, Clustered, Huge}
	allFamilies = []Family{V4, V6, Mixed}
)

func TestRangesAreDeterministic(t *testing.T) {
	for _, shape := range allShapes {
		for _, fam := range allFamilies {
			a := Ranges(shape, fam, 1000, 7)
			b := Ranges(shape, fam, 1000, 7)
			if !slices.Equal(a, b) {
				t.Errorf("%v/%v: the same seed gave different ranges", shape, fam)
			}
		}
	}
}

func TestRangesAreValidAndInFamily(t *testing.T) {
	for _, shape := range allShapes {
		for _, fam := range allFamilies {
			var n4, n6 int
			for _, r := range Ranges(shape, fam, 1000, 7) {
				if !r.IsValid() {
					t.Fatalf("%v/%v: invalid range %v", shape, fam, r)
				}
				if r.From().Is4() {
					n4++
				} else {
					n6++
				}
			}
			if fam == V4 && n6 > 0 || fam == V6 && n4 > 0 {
				t.Errorf("%v/%v: got %d IPv4 and %d IPv6 ranges", shape, fam, n4, n6)
			}
			if fam == Mixed && (n4 == 0 || n6 == 0) {
				t.Errorf("%v/Mixed: got %d IPv4 and %d IPv6 ranges", shape, n4, n6)
			}
		}
	}
}

// The count of ranges in the built set must stay near the request, or the
// n label in a benchmark name means nothing.
func TestRangesKeepTheirCount(t *testing.T) {
	for _, shape := range []Shape{Singles, BGP, Unaligned, Clustered} {
		for _, fam := range allFamilies {
			var b netipx.IPSetBuilder
			for _, r := range Ranges(shape, fam, 100_000, 7) {
				b.AddRange(r)
			}
			s, err := b.IPSet()
			if err != nil {
				t.Fatal(err)
			}
			if got := len(s.Ranges()); got < 80_000 {
				t.Errorf("%v/%v: the built set has %d ranges, want at least 80000", shape, fam, got)
			}
		}
	}
}

func TestClusteredRangesAreInTheBlocks(t *testing.T) {
	const n = 10_000
	blocks := clusterBlocks4(n)
	in := 0
	for _, r := range Ranges(Clustered, V4, n, 7) {
		for _, b := range blocks {
			if b.Contains(r.From()) {
				in++
				break
			}
		}
	}
	if in < n*85/100 {
		t.Errorf("%d of %d ranges are in the cluster blocks, want at least 85%%", in, n)
	}
}

func TestQueriesHitRate(t *testing.T) {
	const n = 20_000
	for _, shape := range allShapes {
		for _, fam := range allFamilies {
			ranges := Ranges(shape, fam, 1000, 7)
			var b netipx.IPSetBuilder
			for _, r := range ranges {
				b.AddRange(r)
			}
			s, err := b.IPSet()
			if err != nil {
				t.Fatal(err)
			}
			for _, mix := range []Mix{Uniform, Skewed, Sorted} {
				for _, rate := range []float64{0, 0.5, 1} {
					hits := 0
					for _, ip := range Queries(ranges, fam, mix, rate, n, 9) {
						if s.Contains(ip) {
							hits++
						}
					}
					got := float64(hits) / n
					if got < rate-0.02 || got > rate+0.02 {
						t.Errorf("%v/%v/%v: hit rate %.3f, want %.1f", shape, fam, mix, got, rate)
					}
				}
			}
		}
	}
}

func TestSortedQueriesAreSorted(t *testing.T) {
	ranges := Ranges(BGP, Mixed, 1000, 7)
	q := Queries(ranges, Mixed, Sorted, 0.5, 1000, 9)
	if !slices.IsSortedFunc(q, netip.Addr.Compare) {
		t.Error("the Sorted mix is not sorted")
	}
}
