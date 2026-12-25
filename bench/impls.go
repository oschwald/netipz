// Package bench compares IP set implementations.
package bench

import (
	"bytes"
	"net/netip"

	"github.com/aromatt/netipds"
	"github.com/gaissmai/bart"
	"github.com/maxmind/mmdbwriter"
	"github.com/maxmind/mmdbwriter/mmdbtype"
	"github.com/oschwald/maxminddb-golang/v2"
	"go4.org/netipx"

	"github.com/oschwald/netipz"
	"github.com/oschwald/netipz/internal/layout"
)

// maxPrefixes is the most prefixes that a prefix-based implementation gets.
// Above this count the build takes too long for a benchmark run.
const maxPrefixes = 20_000_000

// maxMMDBRanges is the most ranges that the MMDB implementation gets.
const maxMMDBRanges = 1_000_000

// An impl is one implementation of an IP set.
//
//nolint:govet // The list of implementations reads better with the name first.
type impl struct {
	name string
	// build returns a function that looks up every query and returns the
	// count of hits. The loop in that function calls a concrete type, so
	// that no interface call is in the measured path. ok is false if the
	// implementation cannot hold the input.
	build func(ranges []netipx.IPRange) (lookup func(q []netip.Addr) int, ok bool)
}

var impls = []impl{
	{"netipx", buildNetipx},
	{"A-bounds", buildBounds},
	{"B-jump", buildJump},
	{"public", buildPublic},
	{"bart", buildBart},
	{"bart-frozen", buildBartFrozen},
	{"netipds", buildNetipds},
	{"mmdb", buildMMDB},
}

func buildNetipx(ranges []netipx.IPRange) (func(q []netip.Addr) int, bool) {
	var b netipx.IPSetBuilder
	for _, r := range ranges {
		b.AddRange(r)
	}
	s, err := b.IPSet()
	if err != nil {
		panic(err)
	}
	return func(q []netip.Addr) int {
		hits := 0
		for _, ip := range q {
			if s.Contains(ip) {
				hits++
			}
		}
		return hits
	}, true
}

// boundsSet is candidate A: one boundary array per address family.
type boundsSet struct {
	v4 []uint32
	v6 []layout.U128
}

func (s *boundsSet) Contains(ip netip.Addr) bool {
	if ip.Is4() {
		return layout.Contains4(s.v4, layout.Key4(ip))
	}
	k, ok := layout.Key6NoZone(ip)
	return ok && layout.Contains6(s.v6, k)
}

func buildBounds(ranges []netipx.IPRange) (func(q []netip.Addr) int, bool) {
	b4, b6 := boundsOf(ranges)
	s := &boundsSet{v4: b4, v6: b6}
	return func(q []netip.Addr) int {
		hits := 0
		for _, ip := range q {
			if s.Contains(ip) {
				hits++
			}
		}
		return hits
	}, true
}

// jumpSet is candidate B: a boundary array with a jump table per address
// family.
type jumpSet struct {
	v4 *layout.Jump4
	v6 *layout.Jump6
}

func (s *jumpSet) Contains(ip netip.Addr) bool {
	if ip.Is4() {
		return s.v4.Contains(layout.Key4(ip))
	}
	k, ok := layout.Key6NoZone(ip)
	return ok && s.v6.Contains(k)
}

func buildJump(ranges []netipx.IPRange) (func(q []netip.Addr) int, bool) {
	b4, b6 := boundsOf(ranges)
	s := &jumpSet{v4: layout.NewJump4(b4), v6: layout.NewJump6(b6)}
	return func(q []netip.Addr) int {
		hits := 0
		for _, ip := range q {
			if s.Contains(ip) {
				hits++
			}
		}
		return hits
	}, true
}

// buildPublic builds the exported IPSet, which is what a user of the module
// gets.
func buildPublic(ranges []netipx.IPRange) (func(q []netip.Addr) int, bool) {
	var b netipz.IPSetBuilder
	for _, r := range ranges {
		b.AddRange(ourRange(r))
	}
	s, err := b.IPSet()
	if err != nil {
		panic(err)
	}
	return func(q []netip.Addr) int {
		hits := 0
		for _, ip := range q {
			if s.Contains(ip) {
				hits++
			}
		}
		return hits
	}, true
}

func buildBart(ranges []netipx.IPRange) (func(q []netip.Addr) int, bool) {
	t := newBartLite(ranges)
	if t == nil {
		return nil, false
	}
	return func(q []netip.Addr) int {
		hits := 0
		for _, ip := range q {
			if t.Contains(ip) {
				hits++
			}
		}
		return hits
	}, true
}

func newBartLite(ranges []netipx.IPRange) *bart.Lite {
	prefixes, ok := prefixesOf(ranges)
	if !ok {
		return nil
	}
	t := new(bart.Lite)
	for _, p := range prefixes {
		t.Insert(p)
	}
	return t
}

func buildBartFrozen(ranges []netipx.IPRange) (func(q []netip.Addr) int, bool) {
	t := newBartLite(ranges)
	if t == nil {
		return nil, false
	}
	frozen := t.AggregatePersist().Freeze()
	return func(q []netip.Addr) int {
		hits := 0
		for _, ip := range q {
			if frozen.Contains(ip) {
				hits++
			}
		}
		return hits
	}, true
}

func buildNetipds(ranges []netipx.IPRange) (func(q []netip.Addr) int, bool) {
	prefixes, ok := prefixesOf(ranges)
	if !ok {
		return nil, false
	}
	var b netipds.PrefixSetBuilder
	for _, p := range prefixes {
		if err := b.Add(p); err != nil {
			panic(err)
		}
	}
	s := b.PrefixSet()
	return func(q []netip.Addr) int {
		hits := 0
		for _, ip := range q {
			if s.Encompasses(netip.PrefixFrom(ip, ip.BitLen())) {
				hits++
			}
		}
		return hits
	}, true
}

func buildMMDB(ranges []netipx.IPRange) (func(q []netip.Addr) int, bool) {
	if len(ranges) > maxMMDBRanges {
		return nil, false
	}
	ipVersion := 4
	if ranges[0].From().Is6() {
		ipVersion = 6
	}
	for _, r := range ranges {
		// An IPv6 tree holds IPv4 under ::/96, so 0.0.0.1 would be a hit
		// for a set with ::1. A set of both families gets no MMDB.
		if r.From().Is6() != ranges[0].From().Is6() {
			return nil, false
		}
	}
	tree, err := mmdbwriter.New(mmdbwriter.Options{
		DatabaseType:            "ipset-bench",
		IPVersion:               ipVersion,
		IncludeReservedNetworks: true,
		DisableIPv4Aliasing:     true,
	})
	if err != nil {
		panic(err)
	}
	for _, r := range ranges {
		err := tree.InsertRange(r.From().AsSlice(), r.To().AsSlice(), mmdbtype.Bool(true))
		if err != nil {
			panic(err)
		}
	}
	var buf bytes.Buffer
	if _, err := tree.WriteTo(&buf); err != nil {
		panic(err)
	}
	db, err := maxminddb.OpenBytes(buf.Bytes())
	if err != nil {
		panic(err)
	}
	return func(q []netip.Addr) int {
		hits := 0
		for _, ip := range q {
			result := db.Lookup(ip)
			if err := result.Err(); err != nil {
				panic(err)
			}
			if result.Found() {
				hits++
			}
		}
		return hits
	}, true
}

// boundsOf returns the boundary arrays for ranges, one per address family.
func boundsOf(ranges []netipx.IPRange) ([]uint32, []layout.U128) {
	var spans4 []layout.Span[uint32]
	var spans6 []layout.Span[layout.U128]
	for _, r := range ranges {
		// netipx skips an invalid range too.
		if !r.IsValid() {
			continue
		}
		if r.From().Is4() {
			spans4 = append(
				spans4,
				layout.Span[uint32]{From: layout.Key4(r.From()), To: layout.Key4(r.To())},
			)
		} else {
			spans6 = append(
				spans6,
				layout.Span[layout.U128]{From: layout.Key6(r.From()), To: layout.Key6(r.To())},
			)
		}
	}
	return layout.FromSpans4(spans4), layout.FromSpans6(spans6)
}

// prefixesOf returns the prefixes that cover ranges. ok is false if the
// count is above maxPrefixes.
func prefixesOf(ranges []netipx.IPRange) (prefixes []netip.Prefix, ok bool) {
	prefixes = make([]netip.Prefix, 0, len(ranges))
	for _, r := range ranges {
		// AppendPrefixes returns nil for a range that is not valid, and
		// that would drop the prefixes so far.
		if !r.IsValid() {
			continue
		}
		prefixes = r.AppendPrefixes(prefixes)
		if len(prefixes) > maxPrefixes {
			return nil, false
		}
	}
	return prefixes, true
}

// ourRange converts a generated range to a range of netipz.
func ourRange(r netipx.IPRange) netipz.IPRange {
	return netipz.IPRangeFrom(r.From(), r.To())
}
