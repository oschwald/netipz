//go:build ignore

// Run this check from the iprbench checkout. See RESULTS.md.
package main

import (
	"fmt"
	"runtime"
	"slices"

	"github.com/gaissmai/bart"
	"local/iprbench/common"

	"github.com/oschwald/netipz"
)

func main() {
	routes := common.ReadFullTableShuffled("testdata/prefixes.txt.gz")
	for _, n := range []int{1_000_000, len(routes)} {
		var lite bart.Lite
		for _, p := range routes[:n] {
			lite.Insert(p)
		}
		var set *netipz.IPSet
		setBytes := common.HeapDelta(func() {
			var builder netipz.IPSetBuilder
			for _, p := range routes[:n] {
				builder.AddPrefix(p)
			}
			set = common.Must(builder.IPSet())
		})
		var frozen *bart.LiteFrozen
		frozenBytes := common.HeapDelta(func() { frozen = lite.Freeze() })
		runtime.KeepAlive(frozen)
		fmt.Printf("Bytes per route for %d routes, netipz %.4f, LiteFrozen %.4f\n",
			n, setBytes/float64(n), frozenBytes/float64(n))
		agg := lite.AggregatePersist()
		if !slices.Equal(set.Prefixes(), slices.Collect(agg.AllSorted())) {
			panic("netipz and bart disagree on the aggregated prefixes")
		}
		fmt.Printf("%d routes (%d IPv4, %d IPv6), %d merged ranges\n",
			n, lite.Size4(), lite.Size6(), len(set.Ranges()))
		if n != len(routes) {
			continue
		}
		for _, kind := range common.ProbeKinds {
			probes := common.ProbesFor(kind, common.ModeCold, routes)
			for _, ip := range probes {
				if set.Contains(ip) == kind.Miss || frozen.Contains(ip) == kind.Miss {
					panic(fmt.Sprintf("unexpected %s result for %v", kind.Name, ip))
				}
			}
			fmt.Printf("%s passed %d probes\n", kind.Name, len(probes))
		}
	}
}
