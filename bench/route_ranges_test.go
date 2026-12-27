//go:build ignore

// Run these benchmarks from the iprbench checkout. See RESULTS.md.
package bench

import (
	"encoding/binary"
	"math/rand/v2"
	"net/netip"
	"runtime"
	"testing"

	"local/iprbench/common"

	"github.com/oschwald/netipz"
)

func BenchmarkRouteRanges(b *testing.B) {
	set := buildRoutes(common.ReadFullTableShuffled("testdata/prefixes.txt.gz"))
	b.ReportAllocs()
	for b.Loop() {
		set.Ranges()
	}
}

// Keep the original probes so adding local routes changes only the index.
// Time hits on the new routes separately.
func BenchmarkRouteMix(b *testing.B) {
	table := common.ReadFullTableShuffled("testdata/prefixes.txt.gz")
	for _, name := range []string{"original", "v4", "v6", "ula"} {
		extra := internalRoutes(name)
		routes := append(table[:len(table):len(table)], extra...)
		b.Run(name, func(b *testing.B) {
			var set *netipz.IPSet
			size := common.HeapDelta(func() { set = buildRoutes(routes) })
			b.Run("build", func(b *testing.B) {
				for b.Loop() {
					buildRoutes(routes)
				}
				b.ReportMetric(size/float64(len(routes)), "B/route")
				b.ReportMetric(
					float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(len(routes)),
					"ns/route",
				)
			})
			for _, kind := range common.ProbeKinds {
				probes := common.ProbesFor(kind, common.ModeCold, table)
				if name == "v4" && !probes[0].Is4() ||
					(name == "v6" || name == "ula") && probes[0].Is4() {
					continue
				}
				if kind.Miss && name != "original" {
					continue
				}
				b.Run(
					kind.Name,
					func(b *testing.B) { benchRouteQueries(b, set, probes, !kind.Miss) },
				)
			}
			if len(extra) > 1 {
				probes := make([]netip.Addr, 1<<20)
				r := rand.New(rand.NewPCG(15, 2))
				for i := range probes {
					probes[i] = extra[r.IntN(len(extra))].Addr()
				}
				b.Run("internal", func(b *testing.B) { benchRouteQueries(b, set, probes, true) })
			}
			runtime.KeepAlive(set)
		})
	}
}

func buildRoutes(routes []netip.Prefix) *netipz.IPSet {
	var builder netipz.IPSetBuilder
	for _, p := range routes {
		builder.AddPrefix(p)
	}
	return common.Must(builder.IPSet())
}

func internalRoutes(name string) []netip.Prefix {
	switch name {
	case "original":
		return nil
	case "ula":
		return []netip.Prefix{netip.MustParsePrefix("fd00::/8")}
	}

	r := rand.New(rand.NewPCG(13, 1))
	routes := make([]netip.Prefix, 1000)
	for i := range routes {
		k := r.Uint32()
		if name == "v6" {
			var ip [16]byte
			binary.BigEndian.PutUint64(ip[:], 0xfd12345600000000|uint64(k))
			routes[i] = netip.PrefixFrom(netip.AddrFrom16(ip), 64)
			continue
		}
		// The mix of hosts, links, small subnets and VLANs from issue #12.
		bits := 24
		switch {
		case i < 300:
			bits = 32
		case i < 600:
			bits = 30 + r.IntN(2)
		case i < 800:
			bits = 25 + r.IntN(5)
		}
		ip := netip.AddrFrom4([4]byte{10, byte(k >> 16), byte(k >> 8), byte(k)})
		routes[i] = netip.PrefixFrom(ip, bits).Masked()
	}
	return routes
}

func benchRouteQueries(b *testing.B, set *netipz.IPSet, ips []netip.Addr, want bool) {
	for _, ip := range ips {
		if set.Contains(ip) != want {
			b.Fatalf("unexpected result for %v", ip)
		}
	}
	hits := 0
	for b.Loop() {
		for _, ip := range ips {
			if set.Contains(ip) {
				hits++
			}
		}
	}
	runtime.KeepAlive(hits)
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(len(ips)), "ns/lookup")
}
