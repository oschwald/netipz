//go:build ignore

// Run this benchmark from the iprbench checkout. See RESULTS.md.
package bench

import (
	"testing"

	"local/iprbench/common"

	"github.com/oschwald/netipz"
)

func BenchmarkRouteRanges(b *testing.B) {
	var builder netipz.IPSetBuilder
	for _, p := range common.ReadFullTableShuffled("testdata/prefixes.txt.gz") {
		builder.AddPrefix(p)
	}
	set := common.Must(builder.IPSet())
	b.ReportAllocs()
	for b.Loop() {
		set.Ranges()
	}
}
