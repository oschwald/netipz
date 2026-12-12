package bench

import (
	"fmt"
	"net"
	"net/netip"
	"testing"

	"go4.org/netipx"

	"github.com/oschwald/netipz"
	"github.com/oschwald/netipz/bench/gen"
)

// BenchmarkAPI runs every exported function and method of netipz and the
// netipx function of the same name on the same input. Each result has the
// time and the allocations of one call.
func BenchmarkAPI(b *testing.B) {
	benchHelpers(b)
	benchRange(b)
	for _, fam := range []gen.Family{gen.V4, gen.V6} {
		for _, n := range []int{10, 1000} {
			name := fmt.Sprintf("fam=%v/n=%d", fam, n)
			b.Run("impl=netipx/"+name, func(b *testing.B) {
				benchSet[*netipx.IPSet, netipx.IPRange, netipx.IPSetBuilder](
					b, fam, n, func(r netipx.IPRange) netipx.IPRange { return r },
				)
			})
			b.Run("impl=netipz/"+name, func(b *testing.B) {
				benchSet[*netipz.IPSet, netipz.IPRange, netipz.IPSetBuilder](b, fam, n, ourRange)
			})
		}
	}
}

var (
	sinkAddr   netip.Addr
	sinkPrefix netip.Prefix
	sinkBytes  []byte
	sinkNet    *net.IPNet
	sinkAny    any
)

func benchHelpers(b *testing.B) {
	std4, std6 := net.ParseIP("192.0.2.77"), net.ParseIP("2001:db8::77")
	ip4, ip6 := netip.MustParseAddr("192.0.2.77"), netip.MustParseAddr("2001:db8::77")
	zoned := netip.MustParseAddr("fe80::77%eth0")
	p4, p6 := netip.MustParsePrefix("192.0.2.77/20"), netip.MustParsePrefix("2001:db8::77/44")
	q4, q6 := netip.MustParsePrefix("192.0.3.77/20"), netip.MustParsePrefix("2001:db8::78/44")
	_, net4, err := net.ParseCIDR("192.0.2.0/24")
	if err != nil {
		b.Fatal(err)
	}
	_, net6, err := net.ParseCIDR("2001:db8::/32")
	if err != nil {
		b.Fatal(err)
	}

	for _, c := range []struct {
		name string
		std  net.IP
	}{{"v4", std4}, {"v6", std6}} {
		pair(b, "FromStdIP/"+c.name,
			func() { sinkAddr, _ = netipx.FromStdIP(c.std) },
			func() { sinkAddr, _ = netipz.FromStdIP(c.std) })
		pair(b, "MustFromStdIP/"+c.name,
			func() { sinkAddr = netipx.MustFromStdIP(c.std) },
			func() { sinkAddr = netipz.MustFromStdIP(c.std) })
		pair(
			b,
			"FromStdIPRaw/"+c.name,
			func() { sinkAddr, _ = netipx.FromStdIPRaw(c.std) }, //nolint:staticcheck // the deprecated API is under test
			func() { sinkAddr, _ = netipz.FromStdIPRaw(c.std) },
		) //nolint:staticcheck // the deprecated API is under test
		pair(b, "FromStdAddr/"+c.name,
			func() { ap, _ := netipx.FromStdAddr(c.std, 443, ""); sinkAddr = ap.Addr() },
			func() { ap, _ := netipz.FromStdAddr(c.std, 443, ""); sinkAddr = ap.Addr() })
	}
	pair(b, "FromStdAddr/zone",
		func() { ap, _ := netipx.FromStdAddr(std6, 443, "eth0"); sinkAddr = ap.Addr() },
		func() { ap, _ := netipz.FromStdAddr(std6, 443, "eth0"); sinkAddr = ap.Addr() })

	for _, s := range []string{"192.0.2.77", "192.0.2.77/24", "2001:db8::77", "2001:db8::77/64"} {
		_, refErr := netipx.ParsePrefixOrAddr(s)
		_, err := netipz.ParsePrefixOrAddr(s)
		noError(b, refErr, err)
		pair(b, "ParsePrefixOrAddr/"+s,
			func() { sinkAddr, _ = netipx.ParsePrefixOrAddr(s) },
			func() { sinkAddr, _ = netipz.ParsePrefixOrAddr(s) })
	}

	for _, c := range []struct {
		name string
		ip   netip.Addr
	}{{"v4", ip4}, {"v6", ip6}, {"zone", zoned}} {
		pair(
			b,
			"AddrNext/"+c.name,
			func() { sinkAddr = netipx.AddrNext(c.ip) }, //nolint:staticcheck // the deprecated API is under test
			func() { sinkAddr = netipz.AddrNext(c.ip) },
		) //nolint:staticcheck // the deprecated API is under test
		pair(
			b,
			"AddrPrior/"+c.name,
			func() { sinkAddr = netipx.AddrPrior(c.ip) }, //nolint:staticcheck // the deprecated API is under test
			func() { sinkAddr = netipz.AddrPrior(c.ip) },
		) //nolint:staticcheck // the deprecated API is under test
		pair(b, "AddrIPNet/"+c.name,
			func() { sinkNet = netipx.AddrIPNet(c.ip) },
			func() { sinkNet = netipz.AddrIPNet(c.ip) })
	}

	for _, c := range []struct {
		name string
		p, q netip.Prefix
		std  *net.IPNet
	}{{"v4", p4, q4, net4}, {"v6", p6, q6, net6}} {
		pair(b, "FromStdIPNet/"+c.name,
			func() { sinkPrefix, _ = netipx.FromStdIPNet(c.std) },
			func() { sinkPrefix, _ = netipz.FromStdIPNet(c.std) })
		pair(b, "RangeOfPrefix/"+c.name,
			func() { sinkAddr = netipx.RangeOfPrefix(c.p).To() },
			func() { sinkAddr = netipz.RangeOfPrefix(c.p).To() })
		pair(b, "PrefixIPNet/"+c.name,
			func() { sinkNet = netipx.PrefixIPNet(c.p) },
			func() { sinkNet = netipz.PrefixIPNet(c.p) })
		pair(b, "PrefixLastIP/"+c.name,
			func() { sinkAddr = netipx.PrefixLastIP(c.p) },
			func() { sinkAddr = netipz.PrefixLastIP(c.p) })
		pair(b, "ComparePrefix/"+c.name,
			func() { sink += netipx.ComparePrefix(c.p, c.q) },
			func() { sink += netipz.ComparePrefix(c.p, c.q) })
	}
}

func benchRange(b *testing.B) {
	for _, c := range []struct{ name, from, to, in, text, block string }{
		{"v4", "10.0.0.1", "10.255.255.254", "10.3.4.5", "10.0.0.1-10.255.255.254", "10.0.0.0-10.255.255.255"},
		{
			"v6", "2001:db8::1", "2001:db8:ffff:ffff:ffff:ffff:ffff:fffe", "2001:db8:3::5",
			"2001:db8::1-2001:db8:ffff:ffff:ffff:ffff:ffff:fffe", "2001:db8::-2001:db8:ffff:ffff:ffff:ffff:ffff:ffff",
		},
	} {
		from, to, in := netip.MustParseAddr(
			c.from,
		), netip.MustParseAddr(
			c.to,
		), netip.MustParseAddr(
			c.in,
		)
		ref, ours := netipx.IPRangeFrom(from, to), netipz.IPRangeFrom(from, to)
		refIn, oursIn := netipx.IPRangeFrom(in, to), netipz.IPRangeFrom(in, to)
		refBlock, oursBlock := netipx.MustParseIPRange(c.block), netipz.MustParseIPRange(c.block)
		text := []byte(c.text)
		buf := make([]byte, 0, 128)
		dst := make([]netip.Prefix, 0, 512)

		pair(b, "IPRangeFrom/"+c.name,
			func() { sinkAddr = netipx.IPRangeFrom(from, to).From() },
			func() { sinkAddr = netipz.IPRangeFrom(from, to).From() })
		pair(b, "IPRange.From+To/"+c.name,
			func() { sinkAddr, sinkAddr = ref.From(), ref.To() },
			func() { sinkAddr, sinkAddr = ours.From(), ours.To() })
		_, refErr := netipx.ParseIPRange(c.text)
		_, err := netipz.ParseIPRange(c.text)
		noError(b, refErr, err)
		pair(b, "ParseIPRange/"+c.name,
			func() { r, _ := netipx.ParseIPRange(c.text); sinkAddr = r.To() },
			func() { r, _ := netipz.ParseIPRange(c.text); sinkAddr = r.To() })
		pair(b, "MustParseIPRange/"+c.name,
			func() { sinkAddr = netipx.MustParseIPRange(c.text).To() },
			func() { sinkAddr = netipz.MustParseIPRange(c.text).To() })
		pair(b, "ParseIPRange-error/"+c.name,
			func() { _, err := netipx.ParseIPRange(c.from); sinkAny = err },
			func() { _, err := netipz.ParseIPRange(c.from); sinkAny = err })
		pair(b, "IPRange.String/"+c.name,
			func() { sink += len(ref.String()) },
			func() { sink += len(ours.String()) })
		pair(b, "IPRange.AppendTo/"+c.name,
			func() { sinkBytes = ref.AppendTo(buf) },
			func() { sinkBytes = ours.AppendTo(buf) })
		_, refErr = ref.MarshalText()
		_, err = ours.MarshalText()
		noError(
			b,
			refErr,
			err,
			new(netipx.IPRange).UnmarshalText(text),
			new(netipz.IPRange).UnmarshalText(text),
		)
		pair(b, "IPRange.MarshalText/"+c.name,
			func() { sinkBytes, _ = ref.MarshalText() },
			func() { sinkBytes, _ = ours.MarshalText() })
		pair(b, "IPRange.UnmarshalText/"+c.name,
			func() { var r netipx.IPRange; _ = r.UnmarshalText(text); sinkAddr = r.To() },
			func() { var r netipz.IPRange; _ = r.UnmarshalText(text); sinkAddr = r.To() })
		pair(b, "IPRange.IsZero/"+c.name,
			func() { sink += btoi(ref.IsZero()) },
			func() { sink += btoi(ours.IsZero()) })
		pair(b, "IPRange.IsValid/"+c.name,
			func() { sink += btoi(ref.IsValid()) },
			func() { sink += btoi(ours.IsValid()) })
		pair(
			b,
			"IPRange.Valid/"+c.name,
			func() { sink += btoi(ref.Valid()) }, //nolint:staticcheck // the deprecated API is under test
			func() { sink += btoi(ours.Valid()) },
		) //nolint:staticcheck // the deprecated API is under test
		pair(b, "IPRange.Contains/"+c.name,
			func() { sink += btoi(ref.Contains(in)) },
			func() { sink += btoi(ours.Contains(in)) })
		pair(b, "IPRange.Overlaps/"+c.name,
			func() { sink += btoi(ref.Overlaps(refIn)) },
			func() { sink += btoi(ours.Overlaps(oursIn)) })
		// The range needs the largest count of prefixes for its length.
		pair(b, "IPRange.Prefixes-many/"+c.name,
			func() { sink += len(ref.Prefixes()) },
			func() { sink += len(ours.Prefixes()) })
		pair(b, "IPRange.Prefixes-one/"+c.name,
			func() { sink += len(refBlock.Prefixes()) },
			func() { sink += len(oursBlock.Prefixes()) })
		pair(b, "IPRange.AppendPrefixes-many/"+c.name,
			func() { sink += len(ref.AppendPrefixes(dst)) },
			func() { sink += len(ours.AppendPrefixes(dst)) })
		pair(b, "IPRange.AppendPrefixes-one/"+c.name,
			func() { sink += len(refBlock.AppendPrefixes(dst)) },
			func() { sink += len(oursBlock.AppendPrefixes(dst)) })
		pair(b, "IPRange.Prefix-ok/"+c.name,
			func() { sinkPrefix, _ = refBlock.Prefix() },
			func() { sinkPrefix, _ = oursBlock.Prefix() })
		pair(b, "IPRange.Prefix-not/"+c.name,
			func() { sinkPrefix, _ = ref.Prefix() },
			func() { sinkPrefix, _ = ours.Prefix() })
	}
}

// fullSetAPI is the whole method set of IPSet.
type fullSetAPI[S any, R any] interface {
	setAPI[S, R]
	Equal(S) bool
	ContainsRange(R) bool
	OverlapsRange(R) bool
	RemoveFreePrefix(uint8) (netip.Prefix, S, bool)
}

// fullBuilderAPI is the whole method set of IPSetBuilder.
type fullBuilderAPI[S any, R any, B any] interface {
	builderAPI[S, R, B]
	Clone() *B
	AddPrefix(netip.Prefix)
	RemovePrefix(netip.Prefix)
	RemoveRange(R)
	Complement()
}

// benchSet runs each method of the set and of the builder on a set of n
// ranges. A builder method runs on a new builder that holds the set, and
// the time includes that start and the build of the result.
func benchSet[S fullSetAPI[S, R], R, B any, PB fullBuilderAPI[S, R, B]](
	b *testing.B, fam gen.Family, n int, toRange func(netipx.IPRange) R,
) {
	ranges := gen.Ranges(gen.BGP, fam, n, seed)
	mk := func(b *testing.B, rr []netipx.IPRange) S {
		bld := PB(new(B))
		for _, r := range rr {
			bld.AddRange(toRange(r))
		}
		s, err := bld.IPSet()
		if err != nil {
			b.Fatal(err)
		}
		return s
	}
	set, same := mk(b, ranges), mk(b, ranges)
	other := mk(b, gen.Ranges(gen.BGP, fam, n, seed+1))
	x := PB(new(B))
	x.AddSet(other)
	x.RemoveSet(set)
	disjoint, err := x.IPSet()
	if err != nil {
		b.Fatal(err)
	}

	mid := ranges[len(ranges)/2]
	inside, err := mid.From().Prefix(mid.From().BitLen())
	if err != nil {
		b.Fatal(err)
	}
	outside := netip.MustParsePrefix("203.0.113.0/24")
	if fam == gen.V6 {
		outside = netip.MustParsePrefix("3fff:9999::/32")
	}
	midRange := toRange(netipx.IPRangeFrom(mid.From(), mid.From()))
	outRange := toRange(netipx.RangeOfPrefix(outside))
	prefixes, ok := prefixesOf(ranges)
	if !ok {
		b.Fatalf("the %d ranges need more than %d prefixes", len(ranges), maxPrefixes)
	}

	// cur is the benchmark that runs now. finish must fail that one and
	// not its parent.
	cur := b
	run := func(name string, f func()) {
		b.Run(name, func(b *testing.B) {
			cur = b
			b.ReportAllocs()
			for b.Loop() {
				f()
			}
		})
	}
	run("IPSet.Contains-hit", func() { sink += btoi(set.Contains(mid.From())) })
	run("IPSet.Contains-miss", func() { sink += btoi(set.Contains(outside.Addr())) })
	run("IPSet.ContainsRange-hit", func() { sink += btoi(set.ContainsRange(midRange)) })
	run("IPSet.ContainsRange-miss", func() { sink += btoi(set.ContainsRange(outRange)) })
	run("IPSet.ContainsPrefix-hit", func() { sink += btoi(set.ContainsPrefix(inside)) })
	run("IPSet.ContainsPrefix-miss", func() { sink += btoi(set.ContainsPrefix(outside)) })
	run("IPSet.OverlapsRange-hit", func() { sink += btoi(set.OverlapsRange(midRange)) })
	run("IPSet.OverlapsRange-miss", func() { sink += btoi(set.OverlapsRange(outRange)) })
	run("IPSet.OverlapsPrefix-hit", func() { sink += btoi(set.OverlapsPrefix(inside)) })
	run("IPSet.OverlapsPrefix-miss", func() { sink += btoi(set.OverlapsPrefix(outside)) })
	run("IPSet.Overlaps-hit", func() { sink += btoi(set.Overlaps(same)) })
	run("IPSet.Overlaps-miss", func() { sink += btoi(set.Overlaps(disjoint)) })
	run("IPSet.Equal-yes", func() { sink += btoi(set.Equal(same)) })
	run("IPSet.Equal-no", func() { sink += btoi(set.Equal(other)) })
	run("IPSet.Ranges", func() { sink += len(set.Ranges()) })
	run("IPSet.Prefixes", func() { sink += len(set.Prefixes()) })
	for _, bits := range []uint8{24, 32, 64} {
		run(fmt.Sprintf("IPSet.RemoveFreePrefix-%d", bits), func() {
			_, _, ok := set.RemoveFreePrefix(bits)
			sink += btoi(ok)
		})
	}

	// start returns a new builder that holds the set.
	start := func() PB {
		bld := PB(new(B))
		bld.AddSet(set)
		return bld
	}
	finish := func(bld PB) {
		if _, err := bld.IPSet(); err != nil {
			cur.Fatal(err)
		}
	}
	run("IPSetBuilder.AddSet+IPSet", func() { finish(start()) })
	run("IPSetBuilder.IPSet-again", func() { finish(x) })
	run("IPSetBuilder.Clone", func() { sinkAny = PB(x.Clone()) })
	run("IPSetBuilder.Add-all", func() {
		bld := PB(new(B))
		for _, r := range ranges {
			bld.Add(r.From())
		}
		finish(bld)
	})
	run("IPSetBuilder.AddPrefix-all", func() {
		bld := PB(new(B))
		for _, p := range prefixes {
			bld.AddPrefix(p)
		}
		finish(bld)
	})
	run("IPSetBuilder.AddRange-all", func() {
		bld := PB(new(B))
		for _, r := range ranges {
			bld.AddRange(toRange(r))
		}
		finish(bld)
	})
	run("IPSetBuilder.Add-one", func() { bld := start(); bld.Add(outside.Addr()); finish(bld) })
	run(
		"IPSetBuilder.AddPrefix-one",
		func() { bld := start(); bld.AddPrefix(outside); finish(bld) },
	)
	run("IPSetBuilder.AddRange-one", func() { bld := start(); bld.AddRange(outRange); finish(bld) })
	run("IPSetBuilder.Remove-one", func() { bld := start(); bld.Remove(mid.From()); finish(bld) })
	run(
		"IPSetBuilder.RemovePrefix-one",
		func() { bld := start(); bld.RemovePrefix(inside); finish(bld) },
	)
	run(
		"IPSetBuilder.RemoveRange-one",
		func() { bld := start(); bld.RemoveRange(midRange); finish(bld) },
	)
	run("IPSetBuilder.Remove-all", func() {
		bld := start()
		for _, r := range ranges {
			bld.Remove(r.From())
		}
		finish(bld)
	})
	run("IPSetBuilder.Complement", func() { bld := start(); bld.Complement(); finish(bld) })
	run("IPSetBuilder.AddSet-other", func() { bld := start(); bld.AddSet(other); finish(bld) })
	run(
		"IPSetBuilder.RemoveSet-other",
		func() { bld := start(); bld.RemoveSet(other); finish(bld) },
	)
	run(
		"IPSetBuilder.Intersect-other",
		func() { bld := start(); bld.Intersect(other); finish(bld) },
	)
}

// pair runs one function of each package under the same name.
func pair(b *testing.B, name string, ref, ours func()) {
	for _, impl := range []struct {
		name string
		f    func()
	}{{"netipx", ref}, {"netipz", ours}} {
		b.Run("impl="+impl.name+"/"+name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				impl.f()
			}
		})
	}
}

// noError stops the benchmark if a call in its setup fails. The timed
// functions drop the same errors, so that they time only the call.
func noError(b *testing.B, errs ...error) {
	b.Helper()
	for _, err := range errs {
		if err != nil {
			b.Fatal(err)
		}
	}
}

func btoi(v bool) int {
	if v {
		return 1
	}
	return 0
}
