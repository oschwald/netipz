package bench

import (
	"fmt"
	"math/bits"
	"math/rand/v2"
	"net/netip"
	"runtime"
	"testing"

	"go4.org/netipx"

	"github.com/oschwald/netipz"
	"github.com/oschwald/netipz/bench/gen"
	"github.com/oschwald/netipz/internal/layout"
)

// The benchmarks in this file compare the exported IPSet with netipx on
// the operations other than a batch of lookups.

// setAPI is the part of the IPSet API that both packages have.
type setAPI[S any, R any] interface {
	Contains(netip.Addr) bool
	ContainsPrefix(netip.Prefix) bool
	OverlapsPrefix(netip.Prefix) bool
	Overlaps(S) bool
	Ranges() []R
	Prefixes() []netip.Prefix
}

// builderAPI is the part of the IPSetBuilder API that both packages have.
type builderAPI[S any, R any, B any] interface {
	*B
	Clone() *B
	Add(netip.Addr)
	Remove(netip.Addr)
	AddRange(R)
	AddSet(S)
	RemoveSet(S)
	Intersect(S)
	IPSet() (S, error)
}

func BenchmarkOps(b *testing.B) {
	for _, fam := range []gen.Family{gen.V4, gen.V6} {
		for _, n := range []int{1000, 100_000, 1_000_000} {
			name := fmt.Sprintf("fam=%v/n=%d", fam, n)
			b.Run(name+"/impl=netipx", func(b *testing.B) {
				benchOps[*netipx.IPSet, netipx.IPRange, netipx.IPSetBuilder](
					b,
					fam,
					n,
					func(r netipx.IPRange) netipx.IPRange { return r },
				)
			})
			b.Run(name+"/impl=public", func(b *testing.B) {
				benchOps[*netipz.IPSet, netipz.IPRange, netipz.IPSetBuilder](b, fam, n, ourRange)
			})
		}
	}
}

// BenchmarkLatency measures one lookup at a time. The index of the next
// query depends on the result of this lookup, so the CPU cannot start the
// next lookup early.
func BenchmarkLatency(b *testing.B) {
	for _, fam := range []gen.Family{gen.V4, gen.V6} {
		for _, n := range []int{1000, 100_000, 1_000_000} {
			// The sets are built in this function, so that a filtered run
			// builds only the sets that it measures.
			b.Run(fmt.Sprintf("fam=%v/n=%d", fam, n), func(b *testing.B) {
				benchLatency(b, fam, n)
			})
		}
	}
}

// BenchmarkSmall measures lookups in sets of a few ranges.
func BenchmarkSmall(b *testing.B) {
	for _, fam := range []gen.Family{gen.V4, gen.V6} {
		for _, n := range []int{1, 4, 16, 64, 256} {
			b.Run(fmt.Sprintf("fam=%v/n=%d", fam, n), func(b *testing.B) {
				ranges := gen.Ranges(gen.BGP, fam, n, seed)
				q := gen.Queries(ranges, fam, gen.Uniform, 0.5, queryBatch, seed)
				for _, name := range []string{"netipx", "public", "bart", "bart-frozen"} {
					b.Run("impl="+name, func(b *testing.B) {
						lookup := checkedLookup(b, name, ranges, q)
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
	}
}

// BenchmarkEmptySet measures the heap bytes each empty set retains.
func BenchmarkEmptySet(b *testing.B) {
	b.Run("impl=netipx", func(b *testing.B) {
		benchEmptySet(b, new(netipx.IPSetBuilder).IPSet)
	})
	b.Run("impl=public", func(b *testing.B) {
		benchEmptySet(b, new(netipz.IPSetBuilder).IPSet)
	})
}

// BenchmarkNested measures a set that is made to nest the jump tables as
// deep as they go, next to a set of the same size with random addresses.
func BenchmarkNested(b *testing.B) {
	for _, keyBits := range []int{32, 128} {
		for _, n := range []int{100, 1000, 100_000, 1_000_000} {
			for _, input := range []string{"nested", "random"} {
				b.Run(fmt.Sprintf("bits=%d/n=%d/input=%s", keyBits, n, input), func(b *testing.B) {
					ranges, q, alone := nestedRanges(keyBits, n)
					if input == "nested" && alone < 2 {
						b.Skip(
							"the address space has no room to nest the tables of a set of this size",
						)
					}
					if input == "random" {
						fam := gen.V4
						if keyBits == 128 {
							fam = gen.V6
						}
						ranges = gen.Ranges(gen.Singles, fam, n, seed)
						q = gen.Queries(ranges, fam, gen.Uniform, 0.5, queryBatch, seed)
					}
					for _, name := range []string{"netipx", "public"} {
						b.Run("impl="+name, func(b *testing.B) {
							runtime.GC()
							var before, after runtime.MemStats
							runtime.ReadMemStats(&before)
							lookup := checkedLookup(b, name, ranges, q)
							runtime.GC()
							runtime.ReadMemStats(&after)
							for b.Loop() {
								sink += lookup(q)
							}
							b.ReportMetric(
								float64(b.Elapsed().Nanoseconds())/float64(b.N)/queryBatch,
								"ns/lookup",
							)
							b.ReportMetric(
								float64(
									int64(after.HeapAlloc)-int64(before.HeapAlloc),
								)/float64(
									len(ranges),
								),
								"B/range",
							)
						})
					}
				})
			}
		}
	}
}

// benchOps runs the operations. toRange converts a generated range to the
// range type of the package under test.
//
//nolint:gocyclo,maintidx // One sub-benchmark for each operation, on one set.
func benchOps[S setAPI[S, R], R, B any, PB builderAPI[S, R, B]](
	b *testing.B, fam gen.Family, n int, toRange func(netipx.IPRange) R,
) {
	ranges := gen.Ranges(gen.BGP, fam, n, seed)
	other := gen.Ranges(gen.BGP, fam, n, seed+1)
	mk := func(b *testing.B, rr []netipx.IPRange) (PB, S) {
		bld := PB(new(B))
		for _, r := range rr {
			bld.AddRange(toRange(r))
		}
		s, err := bld.IPSet()
		if err != nil {
			b.Fatal(err)
		}
		return bld, s
	}
	bld, set := mk(b, ranges)
	_, otherSet := mk(b, other)
	// The generator can return fewer than n ranges, and ranges that touch
	// join in the set. So the time is for each range that set holds. An
	// operation on two sets has the same divisor.
	stored := len(set.Ranges())
	perRange := func(b *testing.B) {
		b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(stored), "ns/range")
	}

	// 1,000 small sets go into a builder that holds n ranges, then one
	// set is built.
	smalls := make([]S, 1000)
	for i := range smalls {
		_, smalls[i] = mk(b, gen.Ranges(gen.Singles, fam, 10, seed+uint64(i)+10))
	}
	b.Run("op=AddSetLoop", func(b *testing.B) {
		for b.Loop() {
			loop, _ := mk(b, nil)
			loop.AddSet(set)
			for _, s := range smalls {
				loop.AddSet(s)
			}
			if _, err := loop.IPSet(); err != nil {
				b.Fatal(err)
			}
		}
		b.ReportMetric(float64(b.Elapsed().Microseconds())/float64(b.N)/1000, "ms/op")
	})

	// One address changes and the set is built again. Each pass starts
	// from a copy of the builder, so the set does not grow with b.N.
	rng := rand.New(rand.NewPCG(seed, 9))
	one := make([]netip.Addr, 1)
	fresh := func(b *testing.B) PB {
		b.StopTimer()
		c := PB(bld.Clone())
		b.StartTimer()
		return c
	}
	b.Run("op=AddOneRebuild", func(b *testing.B) {
		for b.Loop() {
			c := fresh(b)
			gen.RandomAddrs(rng, fam, one)
			c.Add(one[0])
			if _, err := c.IPSet(); err != nil {
				b.Fatal(err)
			}
		}
		b.ReportMetric(float64(b.Elapsed().Microseconds())/float64(b.N)/1000, "ms/op")
	})

	// 100 single adds and removes in turn, then one build.
	b.Run("op=Churn100", func(b *testing.B) {
		for b.Loop() {
			c := fresh(b)
			for range 50 {
				gen.RandomAddrs(rng, fam, one)
				c.Add(one[0])
				gen.RandomAddrs(rng, fam, one)
				c.Remove(one[0])
			}
			if _, err := c.IPSet(); err != nil {
				b.Fatal(err)
			}
		}
		b.ReportMetric(float64(b.Elapsed().Microseconds())/float64(b.N)/1000, "ms/op")
	})

	for _, op := range []string{"Union", "Intersect", "Subtract"} {
		b.Run("op="+op, func(b *testing.B) {
			for b.Loop() {
				x, _ := mk(b, nil)
				x.AddSet(set)
				switch op {
				case "Union":
					x.AddSet(otherSet)
				case "Intersect":
					x.Intersect(otherSet)
				case "Subtract":
					x.RemoveSet(otherSet)
				default:
					b.Fatalf("no operation %q", op)
				}
				if _, err := x.IPSet(); err != nil {
					b.Fatal(err)
				}
			}
			perRange(b)
		})
	}

	b.Run("op=Overlaps", func(b *testing.B) {
		// netipx compares every range of one set with every range of the
		// other. At 100,000 ranges one call took 110 seconds.
		if _, slow := any(set).(*netipx.IPSet); slow && n > 1000 {
			b.Skip("netipx needs n*n comparisons")
		}
		// The two sets share addresses, so use a set that shares none.
		x, _ := mk(b, nil)
		x.AddSet(otherSet)
		x.RemoveSet(set)
		disjoint, err := x.IPSet()
		if err != nil {
			b.Fatal(err)
		}
		for b.Loop() {
			if set.Overlaps(disjoint) {
				b.Fatal("the sets must not overlap")
			}
		}
		perRange(b)
	})

	// The timed loops above draw from rng, so this list has its own stream.
	prefixRNG := rand.New(rand.NewPCG(seed, 10))
	prefixes := make([]netip.Prefix, 4096)
	for i := range prefixes {
		gen.RandomAddrs(prefixRNG, fam, one)
		r := ranges[prefixRNG.IntN(len(ranges))]
		ip := one[0]
		if i&1 == 0 {
			ip = r.From()
		}
		p, err := ip.Prefix(ip.BitLen() - prefixRNG.IntN(12))
		if err != nil {
			b.Fatal(err)
		}
		prefixes[i] = p
	}
	b.Run("op=ContainsPrefix", func(b *testing.B) {
		for b.Loop() {
			for _, p := range prefixes {
				if set.ContainsPrefix(p) {
					sink++
				}
			}
		}
		b.ReportMetric(
			float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(len(prefixes)),
			"ns/query",
		)
	})
	b.Run("op=OverlapsPrefix", func(b *testing.B) {
		for b.Loop() {
			for _, p := range prefixes {
				if set.OverlapsPrefix(p) {
					sink++
				}
			}
		}
		b.ReportMetric(
			float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(len(prefixes)),
			"ns/query",
		)
	})

	b.Run("op=Ranges", func(b *testing.B) {
		for b.Loop() {
			sink += len(set.Ranges())
		}
		perRange(b)
	})
	b.Run("op=Prefixes", func(b *testing.B) {
		for b.Loop() {
			sink += len(set.Prefixes())
		}
		perRange(b)
	})
}

// benchLatency runs the cases of BenchmarkLatency for one set.
func benchLatency(b *testing.B, fam gen.Family, n int) {
	ranges := gen.Ranges(gen.BGP, fam, n, seed)
	q := gen.Queries(ranges, fam, gen.Uniform, 0.5, queryBatch, seed)

	var nb netipx.IPSetBuilder
	var ob netipz.IPSetBuilder
	for _, r := range ranges {
		nb.AddRange(r)
		ob.AddRange(ourRange(r))
	}
	ns, err := nb.IPSet()
	if err != nil {
		b.Fatal(err)
	}
	os, err := ob.IPSet()
	if err != nil {
		b.Fatal(err)
	}
	bt := newBartLite(ranges)
	if bt == nil {
		b.Fatalf("the %d ranges need more than %d prefixes", len(ranges), maxPrefixes)
	}
	frozen := bt.AggregatePersist().Freeze()
	for _, ip := range q {
		want := ns.Contains(ip)
		if os.Contains(ip) != want || bt.Contains(ip) != want || frozen.Contains(ip) != want {
			b.Fatalf("Contains(%v): netipx has %v, and netipz or bart does not", ip, want)
		}
	}

	want := make([]int, len(q))
	for i, ip := range q {
		want[i] = btoi(ns.Contains(ip))
	}
	chain := func(b *testing.B, contains func(netip.Addr) bool) {
		for b.Loop() {
			wrong := 0
			for i := range queryBatch {
				// wrong is always 0, so each lookup uses each address
				// once. The CPU cannot know that before the lookup ends,
				// so it cannot start the next lookup early. A branch on
				// the result would let it predict.
				wrong = btoi(contains(q[(i+wrong)&(queryBatch-1)])) ^ want[i]
			}
			sink += wrong
		}
		b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/queryBatch, "ns/lookup")
	}
	b.Run("impl=netipx", func(b *testing.B) { chain(b, ns.Contains) })
	b.Run("impl=public", func(b *testing.B) { chain(b, os.Contains) })
	b.Run("impl=bart", func(b *testing.B) { chain(b, bt.Contains) })
	b.Run("impl=bart-frozen", func(b *testing.B) { chain(b, frozen.Contains) })
}

// checkedLookup builds the implementation with the given name. It stops
// the benchmark if the implementation cannot hold the input, or if its
// count of hits for q is not the count that netipx gets.
func checkedLookup(
	b *testing.B,
	name string,
	ranges []netipx.IPRange,
	q []netip.Addr,
) func([]netip.Addr) int {
	b.Helper()
	for _, im := range impls {
		if im.name != name {
			continue
		}
		lookup, ok := im.build(ranges)
		if !ok {
			b.Fatalf("%s cannot hold the input", name)
		}
		reference, _ := buildNetipx(ranges)
		if got, want := lookup(q), reference(q); got != want {
			b.Fatalf("got %d hits, netipx got %d", got, want)
		}
		return lookup
	}
	b.Fatalf("no implementation has the name %s", name)
	return nil
}

//nolint:revive // Both heap readings need a full collection to exclude garbage.
func benchEmptySet[S any](b *testing.B, build func() (*S, error)) {
	// Allocate the slice first so both heap readings include it.
	sets := make([]*S, 100_000)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for b.Loop() {
		for i := range sets {
			set, err := build()
			if err != nil {
				b.Fatal(err)
			}
			sets[i] = set
		}
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(sets)
	b.ReportMetric((float64(after.HeapAlloc)-float64(before.HeapAlloc))/float64(len(sets)), "B/set")
}

// nestedRanges returns n single addresses and queries for them. All but a
// few addresses are 2 apart at the low end of the space. Each of the rest
// is alone at the top of a block that is one table bucket of the block
// before it. So each table holds one address and one bucket with all other
// addresses, and that bucket needs a table of its own. alone is the count
// of addresses that are alone.
func nestedRanges(keyBits, n int) (ranges []netipx.IPRange, q []netip.Addr, alone int) {
	addr := func(k layout.U128) netip.Addr {
		if keyBits == 32 {
			return layout.Addr4(uint32(k.Lo))
		}
		return layout.Addr6(k)
	}
	tableBits := bits.Len(uint(2*n)) - 1
	var out []netipx.IPRange
	// The dense addresses are below 2n. They must fit in the lowest bucket
	// of the table that has the address 2^w - 2 alone.
	for w := keyBits; w-tableBits >= bits.Len(uint(2*n)) && len(out) < n-64; w -= tableBits {
		// The address 2^w - 2.
		k := layout.U128{Lo: ^uint64(0) - 1}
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
		out = append(out, netipx.IPRangeFrom(addr(k), addr(k)))
	}
	dense := n - len(out)
	for i := range dense {
		k := layout.U128{Lo: uint64(2 * i)}
		out = append(out, netipx.IPRangeFrom(addr(k), addr(k)))
	}
	rng := rand.New(rand.NewPCG(seed, 3))
	q = make([]netip.Addr, queryBatch)
	for i := range q {
		q[i] = addr(layout.U128{Lo: rng.Uint64N(uint64(2 * dense))})
	}
	return out, q, n - dense
}
