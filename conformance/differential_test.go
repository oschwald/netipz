package conformance

import (
	"bytes"
	"encoding"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"reflect"
	"slices"
	"testing"

	"go4.org/netipx"

	"github.com/oschwald/netipz"
)

// The builder merges a large set at once and keeps the ranges of a small
// set for later. This test mixes both kinds with single adds and removes
// and checks the result against netipx.
func TestSetOpsOfMixedSizesMatchNetipx(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 12))
	randomRange := func() netipz.IPRange {
		from := rng.Uint32N(1 << 20)
		to := from + rng.Uint32N(64)
		if rng.IntN(4) == 0 {
			return netipz.IPRangeFrom(
				netip.AddrFrom16(
					[16]byte{0: 0xfd, 13: byte(from >> 16), 14: byte(from >> 8), 15: byte(from)},
				),
				netip.AddrFrom16(
					[16]byte{0: 0xfd, 13: byte(to >> 16), 14: byte(to >> 8), 15: byte(to)},
				),
			)
		}
		return netipz.IPRangeFrom(
			netip.AddrFrom4([4]byte{10, byte(from >> 16), byte(from >> 8), byte(from)}),
			netip.AddrFrom4([4]byte{10, byte(to >> 16), byte(to >> 8), byte(to)}),
		)
	}
	sets := func(n int) (*netipz.IPSet, *netipx.IPSet) {
		var ours netipz.IPSetBuilder
		var ref netipx.IPSetBuilder
		for range n {
			r := randomRange()
			ours.AddRange(r)
			ref.AddRange(refRange(r))
		}
		got, err := ours.IPSet()
		if err != nil {
			t.Fatal(err)
		}
		want, err := ref.IPSet()
		if err != nil {
			t.Fatal(err)
		}
		return got, want
	}

	var ours netipz.IPSetBuilder
	var ref netipx.IPSetBuilder
	for step := range 400 {
		size := 1 + rng.IntN(3)
		if rng.IntN(10) == 0 {
			size = 500
		}
		got, want := sets(size)
		r := randomRange()
		switch rng.IntN(5) {
		case 0, 1:
			ours.AddSet(got)
			ref.AddSet(want)
		case 2:
			ours.RemoveSet(got)
			ref.RemoveSet(want)
		case 3:
			ours.AddRange(r)
			ref.AddRange(refRange(r))
		default:
			ours.RemoveRange(r)
			ref.RemoveRange(refRange(r))
		}
		if step%50 != 49 {
			continue
		}
		g, err := ours.IPSet()
		if err != nil {
			t.Fatal(err)
		}
		w, err := ref.IPSet()
		if err != nil {
			t.Fatal(err)
		}
		if !sameRanges(g.Ranges(), w.Ranges()) {
			t.Fatalf("step %d: the ranges differ from netipx", step)
		}
	}
}

// A set of a few ranges has no jump table. This set has thousands of
// ranges in each family, so every query here goes through the tables.
func TestQueriesOfLargeSetMatchNetipx(t *testing.T) {
	rng := rand.New(rand.NewPCG(21, 22))
	var ours netipz.IPSetBuilder
	var ref netipx.IPSetBuilder
	var ends []netip.Addr
	for range 4000 {
		from4 := netip.AddrFrom4(
			[4]byte{10, byte(rng.Uint32()), byte(rng.Uint32()), byte(rng.Uint32())},
		)
		// The IPv6 ranges differ in both 64-bit halves of the address.
		from6 := netip.AddrFrom16([16]byte{
			0: 0x20, 1: 0x01, 6: byte(rng.Uint32()), 7: byte(rng.Uint32()),
			13: byte(rng.Uint32()), 14: byte(rng.Uint32()), 15: byte(rng.Uint32()),
		})
		for _, from := range []netip.Addr{from4, from6} {
			to := from
			for range rng.IntN(40) {
				to = to.Next()
			}
			r := netipz.IPRangeFrom(from, to)
			ours.AddRange(r)
			ref.AddRange(refRange(r))
			ends = append(ends, from, to)
		}
	}
	got, err := ours.IPSet()
	if err != nil {
		t.Fatal(err)
	}
	want, err := ref.IPSet()
	if err != nil {
		t.Fatal(err)
	}

	for range 4000 {
		// Most probes are next to the end of a range.
		ip := ends[rng.IntN(len(ends))]
		switch rng.IntN(4) {
		case 0:
			ip = ip.Prev()
		case 1:
			ip = ip.Next()
		case 2:
			ip = netip.AddrFrom4(
				[4]byte{10, byte(rng.Uint32()), byte(rng.Uint32()), byte(rng.Uint32())},
			)
		default:
			// The probe is the end of the range itself.
		}
		to := ip
		for range rng.IntN(50) {
			to = to.Next()
		}
		r := netipz.IPRangeFrom(ip, to)
		p := netip.PrefixFrom(ip, ip.BitLen()-rng.IntN(12)).Masked()
		checkSetQueries(t, got, want, r, p)
	}
}

func TestQueriesOfLargeAlignedAndSparseSetsMatchNetipx(t *testing.T) {
	var ours netipz.IPSetBuilder
	var ref netipx.IPSetBuilder
	add := func(p netip.Prefix) {
		ours.AddPrefix(p)
		ref.AddPrefix(p)
	}
	// Alternate /24s give the bitmap 131,072 aligned boundaries.
	for i := 0; i < 1<<17; i += 2 {
		ip := netip.AddrFrom4([4]byte{byte(i >> 16), byte(i >> 8), byte(i), 0})
		add(netip.PrefixFrom(ip, 24))
	}
	// Put 32 hosts in each /16 of 10.0.0.0/8 to exercise the shared index.
	for i := range 8192 {
		ip := netip.AddrFrom4([4]byte{10, byte(i >> 5), byte(i << 3), 5})
		add(netip.PrefixFrom(ip, 32))
	}
	// Keep 65,536 IPv6 boundaries in one /14 to exercise both empty bucket checks.
	for i := 0; i < 1<<16; i += 2 {
		ip := netip.AddrFrom16([16]byte{0: 0x20, 1: 1, 14: byte(i >> 8), 15: byte(i)})
		ours.Add(ip)
		ref.Add(ip)
	}
	// Cover whole /16s and /14s between boundaries and both ends of each family.
	for _, s := range []string{
		"10.0.0.1/32", "10.1.255.255/32", "192.0.0.0/12", "255.255.255.0/24",
		"::/128", "2008:1000::/32", "2400::/12", "ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff/128",
	} {
		add(netip.MustParsePrefix(s))
	}
	got, want := checkLargeSet(t, &ours, &ref)
	// netipx scans ranges for these queries. Sample hits, gaps and partial overlaps.
	for _, s := range []string{
		"0.0.0.0/24", "0.0.63.0/24", "0.0.64.0/23", "1.255.254.0/24",
		"2.0.0.0/8", "10.0.0.1/32", "10.1.255.254/31", "10.255.248.4/31",
		"128.0.0.0/1", "192.8.0.0/16", "255.255.255.0/24",
		"::/128", "2001::fffe/128", "2001::ffff/128", "2001::fffe/127",
		"2004::/14", "2008:1000::/32", "2008:1000::/31", "2404::/14", "2400::/11", "ffff::/16",
	} {
		p := netip.MustParsePrefix(s)
		checkSetQueries(t, got, want, netipz.RangeOfPrefix(p), p)
	}
}

func TestLargeIPv6BitmapMatchesNetipx(t *testing.T) {
	var ours netipz.IPSetBuilder
	var ref netipx.IPSetBuilder
	add := func(r netipz.IPRange) {
		ours.AddRange(r)
		ref.AddRange(refRange(r))
	}
	// Alternate /48s in one /32 to fill the last level of the bitmap.
	for i := 0; i < 1<<16; i += 2 {
		ip := netip.AddrFrom16([16]byte{0x20, 1, 0x12, 0x34, byte(i >> 8), byte(i)})
		add(netipz.RangeOfPrefix(netip.PrefixFrom(ip, 48)))
	}
	// Add 10,000 internal hosts in a distant /48.
	for i := 1; i < 20_000; i += 2 {
		ip := netip.AddrFrom16([16]byte{0: 0xfd, 14: byte(i >> 8), 15: byte(i)})
		add(netipz.IPRangeFrom(ip, ip))
	}
	// Mix aligned and exact endpoints, including a range across /16s.
	add(netipz.MustParseIPRange("2001:1235::1-2003:1233:ffff:ffff:ffff:ffff:ffff:ffff"))
	for _, s := range []string{
		"::/128", "2003:1234:1::/48", "2003:1234:2::/64", "2003:1235:3::/48",
		"ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff/128",
	} {
		add(netipz.RangeOfPrefix(netip.MustParsePrefix(s)))
	}
	got, want := checkLargeSet(t, &ours, &ref)
	for _, s := range []string{
		"2001:1234:fffe::/48", "2001:1234:ffff::/48", "2001:1234::/32",
		"2002::/16", "2003:1234:2::/64", "2003:1234:2::/63", "fd00::1/128", "fd00::2/127", "ffff::/16",
	} {
		p := netip.MustParsePrefix(s)
		checkSetQueries(t, got, want, netipz.RangeOfPrefix(p), p)
	}
}

func checkLargeSet(
	t *testing.T,
	ours *netipz.IPSetBuilder,
	ref *netipx.IPSetBuilder,
) (*netipz.IPSet, *netipx.IPSet) {
	t.Helper()
	got, err := ours.IPSet()
	if err != nil {
		t.Fatal(err)
	}
	want, err := ref.IPSet()
	if err != nil {
		t.Fatal(err)
	}

	if !sameRanges(got.Ranges(), want.Ranges()) {
		t.Fatal("large set ranges differ from netipx")
	}
	for _, r := range want.Ranges() {
		for _, ip := range []netip.Addr{r.From().Prev(), r.From(), r.To(), r.To().Next()} {
			if ip.IsValid() && got.Contains(ip) != want.Contains(ip) {
				t.Fatalf("Contains(%v) differs from netipx", ip)
			}
		}
	}
	if !slices.Equal(got.Prefixes(), want.Prefixes()) {
		t.Fatal("large set prefixes differ from netipx")
	}
	if n := testing.AllocsPerRun(3, func() { got.Ranges() }); n != 1 {
		t.Fatalf("Ranges allocated %v times, want 1", n)
	}
	return got, want
}

func checkSetQueries(
	t *testing.T,
	got *netipz.IPSet,
	want *netipx.IPSet,
	r netipz.IPRange,
	p netip.Prefix,
) {
	t.Helper()
	ip := r.From()
	samef(t, got.Contains(ip), want.Contains(ip), "Contains(%v)", ip)
	samef(t, got.ContainsRange(r), want.ContainsRange(refRange(r)), "ContainsRange(%v)", r)
	samef(t, got.OverlapsRange(r), want.OverlapsRange(refRange(r)), "OverlapsRange(%v)", r)
	samef(t, got.ContainsPrefix(p), want.ContainsPrefix(p), "ContainsPrefix(%v)", p)
	samef(t, got.OverlapsPrefix(p), want.OverlapsPrefix(p), "OverlapsPrefix(%v)", p)
}

// Ranges converts IPv6 boundaries in chunks. This set has more ranges than
// one chunk, a range that ends where the low 64 bits wrap, and a range that
// ends at the highest address.
func TestRangesOfLargeIPv6Set(t *testing.T) {
	var ours netipz.IPSetBuilder
	var ref netipx.IPSetBuilder
	add := func(r netipz.IPRange) {
		ours.AddRange(r)
		ref.AddRange(refRange(r))
	}
	for i := range 1000 {
		ip := netip.AddrFrom16([16]byte{0: 0xfd, 13: byte(i >> 8), 14: byte(i)})
		add(netipz.IPRangeFrom(ip, ip.Next().Next()))
	}
	add(netipz.MustParseIPRange("fe00::-fe00::ffff:ffff:ffff:ffff"))
	add(netipz.MustParseIPRange("ffff::-ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"))
	add(netipz.MustParseIPRange("10.0.0.0-10.0.0.9"))
	add(netipz.MustParseIPRange("255.0.0.0-255.255.255.255"))
	got, err := ours.IPSet()
	if err != nil {
		t.Fatal(err)
	}
	w, err := ref.IPSet()
	if err != nil {
		t.Fatal(err)
	}
	if !sameRanges(got.Ranges(), w.Ranges()) {
		t.Errorf(
			"got %d ranges that differ from the %d of netipx",
			len(got.Ranges()),
			len(w.Ranges()),
		)
	}
}

// TestRangeAndHelpersMatchNetipx calls each function and method that is
// not part of IPSet with the same input in both packages.
func TestRangeAndHelpersMatchNetipx(t *testing.T) {
	addrs := interestingAddrs()
	rnd := rand.New(rand.NewPCG(3, 4))
	for range 3000 {
		var b [16]byte
		for i := range b {
			// Mostly 0x00 and 0xff bytes give long runs of equal bits.
			b[i] = []byte{0, 0, 0xff, 0xff, 0x80, 0x7f, 1, byte(rnd.Uint32())}[rnd.IntN(8)]
		}
		addrs = append(addrs, netip.AddrFrom16(b), netip.AddrFrom4([4]byte(b[:4])))
	}

	for _, ip := range addrs {
		samef(
			t,
			netipz.AddrNext(ip),
			netipx.AddrNext(ip),
			"AddrNext(%v)",
			ip,
		)
		// A documented difference: an Addr that is not valid and not zero.
		if ip.IsValid() || ip == (netip.Addr{}) {
			samef(
				t,
				netipz.AddrPrior(ip),
				netipx.AddrPrior(ip),
				"AddrPrior(%v)",
				ip,
			)
		}
		samef(t, netipz.AddrIPNet(ip), netipx.AddrIPNet(ip), "AddrIPNet(%v)", ip)

		for _, bits := range []int{-1, 0, 1, 7, 8, 31, 32, 33, 63, 64, 65, 96, 127, 128, 129} {
			p := netip.PrefixFrom(ip, bits)
			samef(t, netipz.PrefixLastIP(p), netipx.PrefixLastIP(p), "PrefixLastIP(%v)", p)
			samef(t, netipz.PrefixIPNet(p), netipx.PrefixIPNet(p), "PrefixIPNet(%v)", p)
			sameRangef(t, netipz.RangeOfPrefix(p), netipx.RangeOfPrefix(p), "RangeOfPrefix(%v)", p)

			q := netip.PrefixFrom(addrs[rnd.IntN(len(addrs))], bits+rnd.IntN(3)-1)
			samef(
				t,
				netipz.ComparePrefix(p, q),
				netipx.ComparePrefix(p, q),
				"ComparePrefix(%v, %v)",
				p,
				q,
			)
			samef(t, netipz.ComparePrefix(p, p), 0, "ComparePrefix(%v, itself)", p)
		}
	}

	check := func(from, to netip.Addr) {
		got, want := netipz.IPRangeFrom(from, to), netipx.IPRangeFrom(from, to)
		sameRangef(t, got, want, "IPRangeFrom(%v, %v)", from, to)
		samef(t, got.IsValid(), want.IsValid(), "%v-%v: IsValid", from, to)
		samef(
			t,
			got.Valid(),
			want.Valid(),
			"%v-%v: Valid",
			from,
			to,
		)
		samef(t, got.IsZero(), want.IsZero(), "%v-%v: IsZero", from, to)
		samef(t, got.String(), want.String(), "%v-%v: String", from, to)
		samef(t, got.AppendTo([]byte("x")), want.AppendTo([]byte("x")), "%v-%v: AppendTo", from, to)
		samef(t, got.Prefixes(), want.Prefixes(), "%v-%v: Prefixes", from, to)
		dst := []netip.Prefix{netip.MustParsePrefix("1.0.0.0/8")}
		samef(
			t,
			got.AppendPrefixes(slices.Clone(dst)),
			want.AppendPrefixes(slices.Clone(dst)),
			"%v-%v: AppendPrefixes",
			from,
			to,
		)
		gotP, gotOK := got.Prefix()
		wantP, wantOK := want.Prefix()
		samef(t, gotP, wantP, "%v-%v: Prefix", from, to)
		samef(t, gotOK, wantOK, "%v-%v: Prefix ok", from, to)

		gotText, gotErr := got.MarshalText()
		wantText, wantErr := want.MarshalText()
		samef(t, gotText, wantText, "%v-%v: MarshalText", from, to)
		samef(t, gotErr, wantErr, "%v-%v: MarshalText error", from, to)
		sameText(t, string(gotText))

		for range 4 {
			ip := addrs[rnd.IntN(len(addrs))]
			samef(t, got.Contains(ip), want.Contains(ip), "%v-%v: Contains(%v)", from, to, ip)
			a, b := ip, addrs[rnd.IntN(len(addrs))]
			o, refO := netipz.IPRangeFrom(a, b), netipx.IPRangeFrom(a, b)
			samef(t, got.Overlaps(o), want.Overlaps(refO), "%v-%v: Overlaps(%v-%v)", from, to, a, b)
		}
		samef(t, got.Contains(from), want.Contains(from), "%v-%v: Contains(From)", from, to)
		samef(t, got.Contains(to), want.Contains(to), "%v-%v: Contains(To)", from, to)
	}
	for _, from := range interestingAddrs() {
		for _, to := range interestingAddrs() {
			check(from, to)
		}
	}
	for range 4000 {
		check(addrs[rnd.IntN(len(addrs))], addrs[rnd.IntN(len(addrs))])
	}
}

func TestTextAndStdConversionsMatchNetipx(t *testing.T) {
	for _, s := range []string{
		"", "-", "10.0.0.1", "10.0.0.1-", "-10.0.0.1", "10.0.0.1-10.0.0.9", "10.0.0.9-10.0.0.1",
		"10.0.0.1-::1", "::1-::2", "fe80::1%eth0-fe80::2%eth0", "fe80::1%a-fe80::2%b", "fe80::1%a-fe80::2",
		"10.0.0.1-10.0.0.2-10.0.0.3", " 10.0.0.1-10.0.0.2", "x-y", "::ffff:1.2.3.4-::ffff:1.2.3.5",
		"1.2.3.4-::ffff:1.2.3.5", "::-ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff", "0.0.0.0-255.255.255.255",
	} {
		sameText(t, s)
	}
	for _, s := range []string{
		"", "/", "x", "192.0.2.1", "192.0.2.1/24", "192.0.2.1/33", "192.0.2.1/", "/24", "2001:db8::68",
		"2001:db8::68/96", "2001:db8::68/129", "fe80::1%eth0", "fe80::1%eth0/64", "fe80::1%a/b", "1.2.3.4/-1",
		"1.2.3.4/08", "1.2.3.4/+8", "a/b/c",
	} {
		got, gotErr := netipz.ParsePrefixOrAddr(s)
		want, wantErr := netipx.ParsePrefixOrAddr(s)
		samef(t, got, want, "ParsePrefixOrAddr(%q)", s)
		samef(t, gotErr == nil, wantErr == nil, "ParsePrefixOrAddr(%q) has no error", s)
	}

	ips := []net.IP{
		nil,
		{},
		{1, 2, 3},
		{1, 2, 3, 4},
		{0, 0, 0, 0},
		{1, 2, 3, 4, 5},
		net.ParseIP(
			"1.2.3.4",
		),
		net.ParseIP("fd00::1"),
		net.ParseIP("::"),
		net.ParseIP("::ffff:255.255.255.255"),
		make(net.IP, 17),
	}
	masks := []net.IPMask{
		nil,
		{},
		{255, 255},
		{255, 0, 255, 0},
		{0, 0, 0, 0},
		{255, 255, 255, 255},
		{255, 240, 0, 0},
		net.CIDRMask(0, 128), net.CIDRMask(64, 128), net.CIDRMask(95, 128), net.CIDRMask(96, 128),
		net.CIDRMask(100, 128), net.CIDRMask(128, 128),
		append(net.CIDRMask(96, 128)[:12], 255, 0, 255, 0), make(net.IPMask, 17),
	}
	for _, ip := range ips {
		got, gotOK := netipz.FromStdIP(ip)
		want, wantOK := netipx.FromStdIP(ip)
		samef(t, got, want, "FromStdIP(%v)", ip)
		samef(t, gotOK, wantOK, "FromStdIP(%v) ok", ip)
		got, gotOK = netipz.FromStdIPRaw(
			ip,
		)
		want, wantOK = netipx.FromStdIPRaw(
			ip,
		)
		samef(t, got, want, "FromStdIPRaw(%v)", ip)
		samef(t, gotOK, wantOK, "FromStdIPRaw(%v) ok", ip)
		samef(
			t,
			panics(func() { netipz.MustFromStdIP(ip) }),
			panics(func() { netipx.MustFromStdIP(ip) }),
			"MustFromStdIP(%v) panics",
			ip,
		)
		if wantOK {
			samef(t, netipz.MustFromStdIP(ip), netipx.MustFromStdIP(ip), "MustFromStdIP(%v)", ip)
		}

		for _, port := range []int{-1, 0, 80, 65535, 65536} {
			for _, zone := range []string{"", "eth0"} {
				got, gotOK := netipz.FromStdAddr(ip, port, zone)
				want, wantOK := netipx.FromStdAddr(ip, port, zone)
				samef(t, got, want, "FromStdAddr(%v, %d, %q)", ip, port, zone)
				samef(t, gotOK, wantOK, "FromStdAddr(%v, %d, %q) ok", ip, port, zone)
			}
		}
		for _, mask := range masks {
			sameStdIPNet(t, ip, mask)
		}
	}
}

// FuzzFromStdIPNet compares FromStdIPNet for every address and mask, of
// any length.
func FuzzFromStdIPNet(f *testing.F) {
	for _, ip := range []net.IP{{10, 0, 0, 0}, net.ParseIP("10.0.0.0"), net.ParseIP("2001:db8::")} {
		for _, mask := range []net.IPMask{
			net.CIDRMask(24, 32), net.CIDRMask(24, 128), net.CIDRMask(95, 128),
			net.CIDRMask(96, 128), net.CIDRMask(104, 128),
			append(net.CIDRMask(96, 128)[:12], 255, 0, 255, 0),
		} {
			f.Add([]byte(ip), []byte(mask))
		}
	}
	f.Fuzz(func(t *testing.T, ip, mask []byte) { sameStdIPNet(t, ip, mask) })
}

func FuzzParseIPRange(f *testing.F) {
	f.Add("10.0.0.1-10.0.0.9")
	f.Add("fe80::1%eth0-fe80::2")
	f.Add("::ffff:1.2.3.4-::ffff:1.2.3.5")
	f.Fuzz(sameText)
}

// sameStdIPNet checks FromStdIPNet against netipx. The results can differ
// only for a mask that does not have the length of the address:
//
//   - An IPv4 address with a 16-byte mask gives the result of netipx for the
//     last 4 bytes of the mask. It is not ok if the other 12 bytes are not
//     all ones.
//   - An IPv6 address with a 4-byte mask is not ok.
func sameStdIPNet(t *testing.T, ip net.IP, mask net.IPMask) {
	t.Helper()
	is4 := ip.To4() != nil
	refMask := mask
	wantNotOK := !is4 && len(mask) == net.IPv4len
	if is4 && len(mask) == net.IPv6len {
		refMask = mask[12:]
		wantNotOK = !bytes.Equal(mask[:12], net.CIDRMask(96, 128)[:12])
	}
	want, wantOK := netipx.FromStdIPNet(&net.IPNet{IP: ip, Mask: refMask})
	if wantNotOK {
		want, wantOK = netip.Prefix{}, false
	}

	got, gotOK := netipz.FromStdIPNet(&net.IPNet{IP: ip, Mask: mask})
	if got != want || gotOK != wantOK {
		t.Errorf("FromStdIPNet(%v, %v) = %v, %v, want %v, %v", ip, mask, got, gotOK, want, wantOK)
	}
	if gotOK && !got.IsValid() {
		t.Errorf("FromStdIPNet(%v, %v) is ok, but the prefix is not valid", ip, mask)
	}
}

// sameText parses s as a range in both packages, with ParseIPRange and
// with UnmarshalText.
func sameText(t *testing.T, s string) {
	t.Helper()
	got, gotErr := netipz.ParseIPRange(s)
	want, wantErr := netipx.ParseIPRange(s)
	samef(t, gotErr == nil, wantErr == nil, "ParseIPRange(%q) has no error", s)
	// The value that comes with an error is also the same.
	sameRangef(t, got, want, "ParseIPRange(%q)", s)
	samef(
		t,
		panics(func() { netipz.MustParseIPRange(s) }),
		wantErr != nil,
		"MustParseIPRange(%q) panics",
		s,
	)

	var gotU netipz.IPRange
	var wantU netipx.IPRange
	gotErr = encoding.TextUnmarshaler(&gotU).UnmarshalText([]byte(s))
	wantErr = encoding.TextUnmarshaler(&wantU).UnmarshalText([]byte(s))
	samef(t, gotErr == nil, wantErr == nil, "UnmarshalText(%q) has no error", s)
	sameRangef(t, gotU, wantU, "UnmarshalText(%q)", s)
	// A second call fails in both packages if the range is not zero.
	gotErr, wantErr = gotU.UnmarshalText([]byte(s)), wantU.UnmarshalText([]byte(s))
	samef(t, gotErr == nil, wantErr == nil, "the second UnmarshalText(%q) has no error", s)
}

// interestingAddrs returns addresses at the ends of both families, next to
// the places where a carry crosses a byte or the 64-bit halves, and with
// the forms that the packages treat in a special way.
func interestingAddrs() []netip.Addr {
	var out []netip.Addr
	for _, s := range []string{
		"0.0.0.0", "0.0.0.1", "0.0.0.255", "0.0.1.0", "10.0.0.0", "10.0.0.1", "10.0.0.6", "10.0.0.255",
		"10.0.1.0", "10.255.255.255", "127.255.255.255", "128.0.0.0", "255.255.255.254", "255.255.255.255",
		"::", "::1", "::ffff", "::1:0", "::ffff:ffff:ffff:ffff", "0:0:0:1::", "0:0:0:1::1",
		"::ffff:0.0.0.0", "::ffff:10.0.0.1", "::ffff:255.255.255.255", "::1:0:0:0",
		"7fff:ffff:ffff:ffff:ffff:ffff:ffff:ffff", "8000::", "fd00::", "fd00::1", "fd00::ffff:ffff:ffff:ffff",
		"fd00:0:0:1::", "fe80::1%eth0", "fe80::2%eth0", "fe80::2%eth1",
		"ffff:ffff:ffff:ffff::", "ffff:ffff:ffff:ffff:ffff:ffff:ffff:fffe", "ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff",
	} {
		out = append(out, netip.MustParseAddr(s))
	}
	// The last one is not valid and is not the zero Addr.
	return append(out, netip.Addr{}, netip.Addr{}.Next())
}

func samef(t *testing.T, got, want any, format string, args ...any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %v, netipx has %v", fmt.Sprintf(format, args...), got, want)
	}
}

func sameRangef(t *testing.T, got netipz.IPRange, want netipx.IPRange, format string, args ...any) {
	t.Helper()
	if got.From() != want.From() || got.To() != want.To() {
		t.Errorf(
			"%s = %v to %v, netipx has %v to %v",
			fmt.Sprintf(format, args...),
			got.From(),
			got.To(),
			want.From(),
			want.To(),
		)
	}
}

func sameRanges(got []netipz.IPRange, want []netipx.IPRange) bool {
	return slices.EqualFunc(got, want, func(g netipz.IPRange, w netipx.IPRange) bool {
		return refRange(g) == w
	})
}

// refRange returns r as a range of netipx.
func refRange(r netipz.IPRange) netipx.IPRange {
	return netipx.IPRangeFrom(r.From(), r.To())
}

func panics(f func()) (panicked bool) {
	defer func() { panicked = recover() != nil }()
	f()
	return false
}
