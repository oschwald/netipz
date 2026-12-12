package gen

import (
	"math/rand/v2"
	"net/netip"
	"slices"
	"testing"

	"go4.org/netipx"

	"github.com/oschwald/netipz/internal/layout"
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

// The benchmarks use one seed for the ranges and for the queries. Half of
// the misses must still be random addresses. With one random stream for
// both, every random address was a hit, and all misses were just past a
// range.
func TestMissesWithTheSeedOfTheRanges(t *testing.T) {
	const n = 4000
	ranges := Ranges(Singles, V4, 100_000, 7)
	in := make(map[netip.Addr]bool, len(ranges))
	for _, r := range ranges {
		in[r.From()] = true
	}
	after := 0
	for _, ip := range Queries(ranges, V4, Uniform, 0, n, 7) {
		k := layout.Key4(ip)
		if in[layout.Addr4(k-1)] || in[layout.Addr4(k-2)] || in[layout.Addr4(k-3)] ||
			in[layout.Addr4(k-4)] {
			after++
		}
	}
	if after < n*45/100 || after > n*55/100 {
		t.Errorf("%d of %d misses are just past a range, want about half", after, n)
	}
}

// In a cluster, an address just past a range is often inside the next
// range. A second draw of the kind of miss for such an address would make
// random misses more than half.
func TestHalfOfTheMissesInClustersAreNearARange(t *testing.T) {
	const n = 1 << 16
	ranges := Ranges(Clustered, V4, 1000, 7)
	ends := make(map[uint32]bool, len(ranges))
	for _, r := range ranges {
		ends[layout.Key4(r.To())] = true
	}
	after := 0
	for _, ip := range Queries(ranges, V4, Uniform, 0, n, 7) {
		k := layout.Key4(ip)
		if ends[k-1] || ends[k-2] || ends[k-3] || ends[k-4] {
			after++
		}
	}
	if after < n*48/100 || after > n*52/100 {
		t.Errorf("%d of %d misses are just past a range, want about half", after, n)
	}
}

func TestSortedQueriesAreSorted(t *testing.T) {
	ranges := Ranges(BGP, Mixed, 1000, 7)
	q := Queries(ranges, Mixed, Sorted, 0.5, 1000, 9)
	if !slices.IsSortedFunc(q, netip.Addr.Compare) {
		t.Error("the Sorted mix is not sorted")
	}
}

func TestRandomAddrsAreInFamily(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	out := make([]netip.Addr, 1000)
	for _, fam := range allFamilies {
		RandomAddrs(rng, fam, out)
		var n4, n6 int
		for _, ip := range out {
			switch {
			case ip.Is4():
				n4++
			case ip.Is6() && ip.Zone() == "":
				n6++
			default:
				t.Fatalf("%v: got %v", fam, ip)
			}
		}
		if fam == V4 && n6 > 0 || fam == V6 && n4 > 0 || fam == Mixed && (n4 == 0 || n6 == 0) {
			t.Errorf("%v: got %d IPv4 and %d IPv6 addresses", fam, n4, n6)
		}
	}
	prev := slices.Clone(out)
	RandomAddrs(rng, Mixed, out)
	if slices.Equal(out, prev) {
		t.Error("a second call must give new addresses")
	}
}

// An IPv6 range can cross a change in the top 64 bits.
func TestAddrInStaysInRange(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	r := netipx.IPRangeFrom(
		layout.Addr6(layout.U128{Hi: 1, Lo: ^uint64(0) - 9}),
		layout.Addr6(layout.U128{Hi: 2, Lo: 5}),
	)
	for range 1000 {
		if ip := addrIn(rng, r); !r.Contains(ip) {
			t.Fatalf("addrIn returned %v, which is not in %v", ip, r)
		}
	}
}

// The n=10000000 benchmark cells are only honest if the built set still
// holds about n ranges.
func TestBGPKeepsItsCountAt10M(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a set of 10M ranges")
	}
	const n = 10_000_000
	ranges := Ranges(BGP, V4, n, 7)
	spans := make([]layout.Span[uint32], len(ranges))
	for i, r := range ranges {
		spans[i] = layout.Span[uint32]{From: layout.Key4(r.From()), To: layout.Key4(r.To())}
	}
	if got := len(layout.FromSpans4(spans)) / 2; got < n*8/10 {
		t.Errorf("the built set has %d ranges, want at least %d", got, n*8/10)
	}
}
