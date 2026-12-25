package bench

import (
	"fmt"
	"math/rand/v2"
	"net/netip"
	"os"
	"runtime"
	"testing"

	"go4.org/netipx"

	"github.com/oschwald/netipz/bench/gen"
)

// queryBatch is the count of addresses in one lookup batch. A small batch
// keeps the search path of every query in the CPU cache and hides the
// cache misses of a large set.
const queryBatch = 1 << 16

const seed = 20261209

// IPSET_BENCH_FULL=1 selects the full grid of the design. The default grid
// is the part that answers how the implementations rank.
var fullGrid = os.Getenv("IPSET_BENCH_FULL") == "1"

type inputCell struct {
	shape gen.Shape
	fam   gen.Family
	n     int
}

func (c inputCell) String() string {
	return fmt.Sprintf("shape=%v/fam=%v/n=%d", c.shape, c.fam, c.n)
}

type queryCell struct {
	mix gen.Mix
	hit float64
}

func (c queryCell) String() string {
	return fmt.Sprintf("mix=%v/hit=%v", c.mix, c.hit)
}

var sink int

func BenchmarkContains(b *testing.B) {
	for _, in := range inputCells() {
		b.Run(in.String(), func(b *testing.B) {
			for _, im := range impls {
				b.Run("impl="+im.name, func(b *testing.B) {
					ranges := gen.Ranges(in.shape, in.fam, in.n, seed)
					lookup, ok := im.build(ranges)
					if !ok {
						b.Skip("the implementation cannot hold this input")
					}
					reference, _ := buildNetipx(ranges)
					for _, qc := range queryCells() {
						b.Run(qc.String(), func(b *testing.B) {
							q := gen.Queries(ranges, in.fam, qc.mix, qc.hit, queryBatch, seed)
							if got, want := lookup(q), reference(q); got != want {
								b.Fatalf("got %d hits, netipx got %d", got, want)
							}
							for b.Loop() {
								sink += lookup(q)
							}
							b.ReportMetric(
								float64(b.Elapsed().Nanoseconds())/float64(b.N)/queryBatch,
								"ns/lookup",
							)
						})
					}
				})
			}
		})
	}
}

// BenchmarkContainsRandom looks up a new random address on each lookup.
// Each batch is a new draw, so the CPU cannot learn the queries. A draw can
// give an address twice. The timer stops while a batch is made.
func BenchmarkContainsRandom(b *testing.B) {
	for _, in := range inputCells() {
		b.Run(in.String(), func(b *testing.B) {
			for _, im := range impls {
				b.Run("impl="+im.name, func(b *testing.B) {
					ranges := gen.Ranges(in.shape, in.fam, in.n, seed)
					lookup, ok := im.build(ranges)
					if !ok {
						b.Skip("the implementation cannot hold this input")
					}
					reference, _ := buildNetipx(ranges)
					// The stream is not one that gen.Ranges or gen.Queries uses.
					rng := rand.New(rand.NewPCG(seed, 2<<32))
					q := make([]netip.Addr, queryBatch)
					gen.RandomAddrs(rng, in.fam, q)
					if got, want := lookup(q), reference(q); got != want {
						b.Fatalf("got %d hits, netipx got %d", got, want)
					}
					hits := 0
					for b.Loop() {
						b.StopTimer()
						gen.RandomAddrs(rng, in.fam, q)
						b.StartTimer()
						hits += lookup(q)
					}
					lookups := float64(b.N) * queryBatch
					b.ReportMetric(float64(b.Elapsed().Nanoseconds())/lookups, "ns/lookup")
					b.ReportMetric(float64(hits)/lookups, "hits/lookup")
				})
			}
		})
	}
}

func BenchmarkBuild(b *testing.B) {
	for _, in := range inputCells() {
		b.Run(in.String(), func(b *testing.B) {
			ranges := gen.Ranges(in.shape, in.fam, in.n, seed)
			built := builtRanges(ranges)
			for _, im := range impls {
				b.Run("impl="+im.name, func(b *testing.B) {
					if _, ok := im.build(ranges); !ok {
						b.Skip("the implementation cannot hold this input")
					}
					for b.Loop() {
						im.build(ranges)
					}
					b.ReportMetric(
						float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(built),
						"ns/range",
					)

					var before, after runtime.MemStats
					runtime.GC()
					runtime.ReadMemStats(&before)
					lookup, _ := im.build(ranges)
					runtime.GC()
					runtime.ReadMemStats(&after)
					b.ReportMetric(
						(float64(after.HeapAlloc)-float64(before.HeapAlloc))/float64(built),
						"B/range",
					)
					runtime.KeepAlive(lookup)
				})
			}
		})
	}
}

func TestBuildBartFrozen(t *testing.T) {
	ranges := []netipx.IPRange{
		netipx.MustParseIPRange("10.0.0.0-10.0.0.127"),
		netipx.MustParseIPRange("10.0.0.128-10.0.0.255"),
		netipx.MustParseIPRange("2001:db8::3-2001:db8::a"),
	}
	for _, input := range [][]netipx.IPRange{nil, ranges} {
		got, ok := buildBartFrozen(input)
		if !ok {
			t.Fatalf("buildBartFrozen(%v) skipped the input", input)
		}
		want, _ := buildNetipx(input)
		for _, r := range ranges {
			for _, ip := range []netip.Addr{r.From().Prev(), r.From(), r.To(), r.To().Next()} {
				q := []netip.Addr{ip}
				if got(q) != want(q) {
					t.Errorf("LiteFrozen and netipx disagree on %v for %v", ip, input)
				}
			}
		}
	}
}

func TestBoundsOfSkipsInvalidRanges(t *testing.T) {
	v4, v6 := boundsOf([]netipx.IPRange{
		{},
		netipx.IPRangeFrom(netip.MustParseAddr("10.0.0.9"), netip.MustParseAddr("10.0.0.1")),
	})
	if len(v4) != 0 || len(v6) != 0 {
		t.Errorf("got %v and %v, want no boundaries", v4, v6)
	}
}

func inputCells() []inputCell {
	sizes := []int{1000, 100_000, 1_000_000}
	fams := []gen.Family{gen.V4, gen.V6}
	if fullGrid {
		sizes = append([]int{10}, sizes...)
		fams = append(fams, gen.Mixed)
	}
	if os.Getenv("IPSET_BENCH_10M") == "1" {
		sizes = append(sizes, 10_000_000)
	}

	var cells []inputCell
	for _, shape := range []gen.Shape{gen.Singles, gen.BGP, gen.Unaligned, gen.Clustered} {
		for _, fam := range fams {
			for _, n := range sizes {
				cells = append(cells, inputCell{shape, fam, n})
			}
		}
	}
	if fullGrid {
		for _, fam := range fams {
			cells = append(cells, inputCell{gen.Huge, fam, 10})
		}
	}
	return cells
}

func queryCells() []queryCell {
	if !fullGrid {
		return []queryCell{
			{gen.Uniform, 0.5},
			{gen.Skewed, 0.5},
			{gen.Sorted, 0.5},
			{gen.Uniform, 0},
			{gen.Uniform, 1},
		}
	}
	var cells []queryCell
	for _, mix := range []gen.Mix{gen.Uniform, gen.Skewed, gen.Sorted} {
		for _, hit := range []float64{0, 0.5, 1} {
			cells = append(cells, queryCell{mix, hit})
		}
	}
	return cells
}

// builtRanges returns the count of ranges in the set built from ranges.
func builtRanges(ranges []netipx.IPRange) int {
	var b netipx.IPSetBuilder
	for _, r := range ranges {
		b.AddRange(r)
	}
	s, err := b.IPSet()
	if err != nil {
		panic(err)
	}
	return len(s.Ranges())
}
