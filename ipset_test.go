package netipz

import (
	"math/rand/v2"
	"net/netip"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"testing"

	"go4.org/netipx"
)

func TestBuilderOrder(t *testing.T) {
	var b IPSetBuilder
	b.AddPrefix(pfx("10.0.0.0/8"))
	b.RemovePrefix(pfx("10.1.0.0/16"))
	b.AddPrefix(pfx("10.1.2.0/24"))
	wantRanges(t, build(t, &b), "10.0.0.0-10.0.255.255", "10.1.2.0-10.1.2.255", "10.2.0.0-10.255.255.255")
}

func TestBuilderSetOps(t *testing.T) {
	other := setOf(t, "10.128.0.0/9", "192.168.0.0/16")
	start := func() *IPSetBuilder {
		var b IPSetBuilder
		b.AddPrefix(pfx("10.0.0.0/8"))
		b.AddPrefix(pfx("fd00::/8"))
		return &b
	}

	b := start()
	b.AddSet(other)
	wantPrefixes(t, build(t, b), "10.0.0.0/8", "192.168.0.0/16", "fd00::/8")

	b = start()
	b.RemoveSet(other)
	wantPrefixes(t, build(t, b), "10.0.0.0/9", "fd00::/8")

	b = start()
	b.Intersect(other)
	wantPrefixes(t, build(t, b), "10.128.0.0/9")

	// netipx empties the set for a nil argument.
	b = start()
	b.Intersect(nil)
	wantPrefixes(t, build(t, b))

	var empty IPSetBuilder
	empty.Complement()
	wantPrefixes(t, build(t, &empty), "0.0.0.0/0", "::/0")

	b = start()
	b.Complement()
	b.Complement()
	if got, want := build(t, b), build(t, start()); !got.Equal(want) {
		t.Errorf("after 2 complements got %v, want %v", got.Ranges(), want.Ranges())
	}
}

func TestBuilderInvalidInput(t *testing.T) {
	var b IPSetBuilder
	b.Add(netip.Addr{})
	b.AddPrefix(netip.Prefix{})
	b.AddRange(netipx.IPRange{})
	b.AddRange(netipx.IPRangeFrom(addr("10.0.0.2"), addr("10.0.0.1")))
	b.AddRange(netipx.IPRangeFrom(addr("10.0.0.1"), addr("::1")))
	b.Remove(netip.Addr{})
	b.RemovePrefix(netip.Prefix{})
	b.RemoveRange(netipx.IPRange{})
	b.Add(addr("10.0.0.1"))

	s, err := b.IPSet()
	if err == nil {
		t.Fatal("the first IPSet call must return an error")
	}
	for _, want := range []string{
		"Add of an address", "AddPrefix of invalid IP/-1", "AddRange of invalid IP to invalid IP",
		"AddRange of 10.0.0.2 to 10.0.0.1", "AddRange of 10.0.0.1 to ::1",
		"Remove of an address", "RemovePrefix of invalid IP/-1", "RemoveRange of invalid IP to invalid IP",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error %q does not contain %q", err, want)
		}
	}
	wantRanges(t, s, "10.0.0.1-10.0.0.1")

	s, err = b.IPSet()
	if err != nil {
		t.Errorf("the second IPSet call returned %v", err)
	}
	wantRanges(t, s, "10.0.0.1-10.0.0.1")
}

// netipx.IPRangeFrom drops the zone, so an address with a zone goes in as
// the address with no zone.
func TestBuilderDropsZones(t *testing.T) {
	var b IPSetBuilder
	b.Add(addr("fe80::1%eth0"))
	wantRanges(t, build(t, &b), "fe80::1-fe80::1")
}

func TestZeroValuesAndNil(t *testing.T) {
	var b IPSetBuilder
	b.AddSet(nil)
	b.RemoveSet(nil)
	s, err := b.IPSet()
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Ranges()) != 0 || len(s.Prefixes()) != 0 {
		t.Errorf("got %v, want an empty set", s.Ranges())
	}
	var z IPSet
	if !z.Equal(s) || !s.Equal(&z) {
		t.Error("the zero IPSet must equal an empty built set")
	}
}

func TestSetDoesNotAliasBuilder(t *testing.T) {
	var b IPSetBuilder
	b.AddPrefix(pfx("10.0.0.0/8"))
	s := build(t, &b)

	stop := make(chan struct{})
	var wg sync.WaitGroup
	// build stops the test if it fails, so stop the readers in a cleanup.
	t.Cleanup(func() {
		close(stop)
		wg.Wait()
	})
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					s.Ranges()
					s.Contains(addr("10.1.2.3"))
				}
			}
		})
	}
	for range 1000 {
		b.RemovePrefix(pfx("10.0.0.0/8"))
		b.Add(addr("1.1.1.1"))
		build(t, &b)
	}
	wantRanges(t, s, "10.0.0.0-10.255.255.255")
}

func TestClone(t *testing.T) {
	var b IPSetBuilder
	b.AddPrefix(pfx("10.0.0.0/8"))
	b.Add(netip.Addr{})
	c := b.Clone()
	c.Add(addr("1.1.1.1"))
	b.Add(addr("2.2.2.2"))
	// netipx does not copy the errors to the clone.
	wantRanges(t, build(t, c), "1.1.1.1-1.1.1.1", "10.0.0.0-10.255.255.255")
	if _, err := b.IPSet(); err == nil {
		t.Error("the original must keep its error")
	}
	wantRanges(t, build(t, &b), "2.2.2.2-2.2.2.2", "10.0.0.0-10.255.255.255")
}

// The pending ranges of this builder have room for one more. A clone that
// shared them would write its next range to the same place as the
// original.
func TestCloneCopiesPendingRanges(t *testing.T) {
	var b IPSetBuilder
	for _, s := range []string{"10.0.0.1", "10.0.0.3", "10.0.0.5", "fd00::1", "fd00::3", "fd00::5"} {
		b.Add(addr(s))
	}
	if cap(b.pending4) == len(b.pending4) || cap(b.pending6) == len(b.pending6) {
		t.Fatal("the test needs pending ranges with spare room")
	}
	c := b.Clone()
	c.Add(addr("10.0.0.7"))
	c.Add(addr("fd00::7"))
	b.Add(addr("10.0.0.9"))
	b.Add(addr("fd00::9"))
	wantRanges(t, build(t, c),
		"10.0.0.1-10.0.0.1", "10.0.0.3-10.0.0.3", "10.0.0.5-10.0.0.5", "10.0.0.7-10.0.0.7",
		"fd00::1-fd00::1", "fd00::3-fd00::3", "fd00::5-fd00::5", "fd00::7-fd00::7")
	wantRanges(t, build(t, &b),
		"10.0.0.1-10.0.0.1", "10.0.0.3-10.0.0.3", "10.0.0.5-10.0.0.5", "10.0.0.9-10.0.0.9",
		"fd00::1-fd00::1", "fd00::3-fd00::3", "fd00::5-fd00::5", "fd00::9-fd00::9")
}

// A clone made before the build must keep the removals that are not in
// the boundary arrays yet.
func TestCloneKeepsPendingRemovals(t *testing.T) {
	var b IPSetBuilder
	b.AddPrefix(pfx("10.0.0.0/30"))
	b.AddPrefix(pfx("fd00::/126"))
	build(t, &b)
	b.Remove(addr("10.0.0.1"))
	b.Remove(addr("fd00::1"))
	c := b.Clone()
	for _, x := range []*IPSetBuilder{c, &b} {
		wantRanges(t, build(t, x),
			"10.0.0.0-10.0.0.0", "10.0.0.2-10.0.0.3", "fd00::-fd00::", "fd00::2-fd00::3")
	}
}

// netipx keeps two builders independent when one is a copy by assignment
// that was made after an IPSet call.
func TestBuilderCopiedAfterBuildIsIndependent(t *testing.T) {
	var a IPSetBuilder
	a.Add(addr("10.0.0.1"))
	a.Add(addr("fd00::1"))
	build(t, &a)
	b := a
	a.Add(addr("10.0.0.5"))
	a.Add(addr("fd00::5"))
	b.Add(addr("10.0.0.9"))
	b.Add(addr("fd00::9"))
	wantRanges(t, build(t, &a),
		"10.0.0.1-10.0.0.1", "10.0.0.5-10.0.0.5", "fd00::1-fd00::1", "fd00::5-fd00::5")
	wantRanges(t, build(t, &b),
		"10.0.0.1-10.0.0.1", "10.0.0.9-10.0.0.9", "fd00::1-fd00::1", "fd00::9-fd00::9")
}

// Clone only reads the builder, so goroutines can clone one builder at the
// same time. The race detector fails this test if Clone writes.
func TestCloneFromManyGoroutines(t *testing.T) {
	var base IPSetBuilder
	for i := range 2000 {
		// The addresses go in from high to low, so a build must sort.
		base.Add(netip.AddrFrom4([4]byte{10, 0, byte(255 - i>>3), byte(2 * i)}))
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			c := base.Clone()
			s, err := c.IPSet()
			if err != nil || len(s.Ranges()) != 2000 {
				t.Errorf("a clone built %d ranges with the error %v", len(s.Ranges()), err)
			}
		})
	}
	wg.Wait()
	if got := len(build(t, &base).Ranges()); got != 2000 {
		t.Errorf("the original built %d ranges", got)
	}
}

// An empty set changes nothing, so it must not make the builder merge the
// ranges that wait for a later merge.
func TestEmptySetDoesNotFlush(t *testing.T) {
	var b IPSetBuilder
	b.AddPrefix(pfx("10.0.0.0/8"))
	build(t, &b)
	b.Add(addr("192.0.2.1"))
	b.RemoveSet(new(IPSet))
	b.AddSet(new(IPSet))
	if len(b.pending4) != 1 || b.pendingRemove {
		t.Errorf("the builder has %d pending ranges, remove = %v", len(b.pending4), b.pendingRemove)
	}
	wantRanges(t, build(t, &b), "10.0.0.0-10.255.255.255", "192.0.2.1-192.0.2.1")
}

// A build must not leave its pending ranges allocated in a builder that
// stays alive.
func TestBuilderDropsPendingBuffers(t *testing.T) {
	var b IPSetBuilder
	for i := range 10000 {
		b.Add(netip.AddrFrom4([4]byte{10, byte(i >> 8), byte(i), 1}))
		b.Add(netip.AddrFrom16([16]byte{0: 0xfd, 13: byte(i >> 8), 14: byte(i), 15: 1}))
	}
	build(t, &b)
	if cap(b.pending4) > 0 || cap(b.pending6) > 0 {
		t.Errorf("the builder keeps room for %d and %d pending ranges", cap(b.pending4), cap(b.pending6))
	}
}

// netipx returns false for a nil argument if the receiver is empty.
func TestOverlapsNilOnEmptySet(t *testing.T) {
	if new(IPSet).Overlaps(nil) {
		t.Error("an empty set overlaps nothing")
	}
}

// Two sets with the same addresses are the same value, whatever the steps
// that made them. Tests that compare sets with reflect.DeepEqual depend on
// it, and it holds for netipx.
func TestEqualSetsAreDeepEqual(t *testing.T) {
	var b IPSetBuilder
	b.AddPrefix(pfx("10.0.0.0/8"))
	b.AddPrefix(pfx("fd00::/8"))
	b.RemovePrefix(pfx("fd00::/8"))
	if got, want := build(t, &b), setOf(t, "10.0.0.0/8"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}
	var c IPSetBuilder
	c.AddPrefix(pfx("10.0.0.0/8"))
	c.Complement()
	c.Complement()
	c.RemovePrefix(pfx("10.0.0.0/8"))
	if got := build(t, &c); !reflect.DeepEqual(got, new(IPSet)) {
		t.Errorf("got %#v, want the zero set", got)
	}
}

func TestContains(t *testing.T) {
	s := setOf(t, "10.0.0.0/8", "255.255.255.255/32", "fd00::/8", "ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff/128")
	for _, ip := range []string{
		"10.0.0.0", "10.255.255.255", "255.255.255.255", "fd00::1",
		"ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff",
	} {
		if !s.Contains(addr(ip)) {
			t.Errorf("Contains(%s) = false", ip)
		}
	}
	for _, ip := range []string{"9.255.255.255", "11.0.0.0", "255.255.255.254", "fe00::", "::"} {
		if s.Contains(addr(ip)) {
			t.Errorf("Contains(%s) = true", ip)
		}
	}
	if s.Contains(netip.Addr{}) {
		t.Error("Contains of the zero Addr = true")
	}
}

func TestContainsZoneAndMapped(t *testing.T) {
	s := setOf(t, "10.0.0.0/8", "fe80::/10")
	if s.Contains(addr("fe80::1%eth0")) {
		t.Error("Contains of an address with a zone = true")
	}
	if !s.Contains(addr("fe80::1")) {
		t.Error("Contains(fe80::1) = false")
	}
	if s.Contains(addr("::ffff:10.0.0.1")) {
		t.Error("Contains(::ffff:10.0.0.1) = true")
	}
}

// A lookup must not allocate, also for an address that is never in a set.
// The one known case that allocates is a zone of more than 16 bytes. A
// check for a zone before the conversion made every IPv6 lookup 7% to 11%
// slower, so that case stays.
func TestContainsDoesNotAllocate(t *testing.T) {
	// The key functions put the bytes of the address on the stack only if
	// the compiler inlines netip.Addr.AsSlice. A debugger turns that off.
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, st := range bi.Settings {
			if st.Key == "-gcflags" && slices.Contains(strings.FieldsFunc(st.Value, func(r rune) bool { return r == '=' || r == ' ' }), "-l") {
				t.Skip("the build has -gcflags=-l, and a lookup allocates if the compiler does not inline")
			}
		}
	}
	s := setOf(t, "10.0.0.0/8", "fe80::/10")
	for _, ip := range []netip.Addr{
		addr("10.1.2.3"), addr("fe80::1"), addr("fe80::1%enp0s31f6"), {},
	} {
		if n := testing.AllocsPerRun(100, func() { s.Contains(ip) }); n != 0 {
			t.Errorf("Contains(%v) made %v allocations", ip, n)
		}
	}
}

func TestRangeAndPrefixQueries(t *testing.T) {
	var b IPSetBuilder
	b.AddRange(rng("10.0.0.0-10.0.0.255"))
	b.AddRange(rng("10.0.1.0-10.0.1.255"))
	b.AddPrefix(pfx("fd00::/8"))
	b.AddPrefix(pfx("240.0.0.0/4"))
	s := build(t, &b)

	check := func(name string, got, want bool) {
		t.Helper()
		if got != want {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	check("ContainsPrefix(10.0.0.0/23)", s.ContainsPrefix(pfx("10.0.0.0/23")), true)
	check("ContainsPrefix(10.0.0.0/22)", s.ContainsPrefix(pfx("10.0.0.0/22")), false)
	check("ContainsPrefix(10.0.0.77/23)", s.ContainsPrefix(pfx("10.0.0.77/23")), true)
	check("ContainsPrefix(fd12::/16)", s.ContainsPrefix(pfx("fd12::/16")), true)
	check("ContainsPrefix(fc00::/7)", s.ContainsPrefix(pfx("fc00::/7")), false)
	check("ContainsPrefix(255.255.255.255/32)", s.ContainsPrefix(pfx("255.255.255.255/32")), true)
	check("ContainsPrefix(invalid)", s.ContainsPrefix(netip.Prefix{}), false)
	check("OverlapsPrefix(10.0.0.0/22)", s.OverlapsPrefix(pfx("10.0.0.0/22")), true)
	check("OverlapsPrefix(10.0.2.0/24)", s.OverlapsPrefix(pfx("10.0.2.0/24")), false)
	check("OverlapsPrefix(fc00::/7)", s.OverlapsPrefix(pfx("fc00::/7")), true)
	check("OverlapsPrefix(invalid)", s.OverlapsPrefix(netip.Prefix{}), false)
	check("ContainsRange(10.0.0.5-10.0.1.5)", s.ContainsRange(rng("10.0.0.5-10.0.1.5")), true)
	check("ContainsRange(10.0.0.5-10.0.2.0)", s.ContainsRange(rng("10.0.0.5-10.0.2.0")), false)
	check("ContainsRange(250.0.0.0-255.255.255.255)", s.ContainsRange(rng("250.0.0.0-255.255.255.255")), true)
	check("OverlapsRange(9.0.0.0-10.0.0.0)", s.OverlapsRange(rng("9.0.0.0-10.0.0.0")), true)
	check("OverlapsRange(9.0.0.0-9.255.255.255)", s.OverlapsRange(rng("9.0.0.0-9.255.255.255")), false)

	// A range with From after To is not valid. netipx reports true for
	// ContainsRange here. This package reports false.
	reversed := netipx.IPRangeFrom(addr("10.0.0.9"), addr("10.0.0.1"))
	check("ContainsRange(reversed)", s.ContainsRange(reversed), false)
	check("OverlapsRange(reversed)", s.OverlapsRange(reversed), false)
	mixed := netipx.IPRangeFrom(addr("10.0.0.1"), addr("fd00::1"))
	check("ContainsRange(mixed)", s.ContainsRange(mixed), false)
	check("OverlapsRange(mixed)", s.OverlapsRange(mixed), false)
	check("ContainsRange(zero)", s.ContainsRange(netipx.IPRange{}), false)

	check("Overlaps(10.0.1.255/32)", s.Overlaps(setOf(t, "10.0.1.255/32")), true)
	check("Overlaps(10.0.2.0/24)", s.Overlaps(setOf(t, "10.0.2.0/24")), false)
	check("Overlaps(fd00::1/128)", s.Overlaps(setOf(t, "fd00::1/128")), true)
	check("Overlaps(zero)", s.Overlaps(&IPSet{}), false)
}

func TestQueriesOnEmptySet(t *testing.T) {
	var s IPSet
	if s.Contains(addr("10.0.0.1")) || s.Contains(addr("::1")) ||
		s.ContainsRange(rng("10.0.0.1-10.0.0.2")) || s.ContainsPrefix(pfx("10.0.0.0/8")) ||
		s.OverlapsRange(rng("10.0.0.1-10.0.0.2")) || s.OverlapsPrefix(pfx("::/0")) ||
		s.Overlaps(&s) || s.Overlaps(setOf(t, "0.0.0.0/0", "::/0")) {
		t.Error("a query on the zero IPSet returned true")
	}
	if _, got, ok := s.RemoveFreePrefix(24); ok || got != &s {
		t.Error("RemoveFreePrefix on the zero IPSet must return the set and ok == false")
	}
}

func TestRemoveFreePrefix(t *testing.T) {
	s := setOf(t, "10.0.0.0/8", "192.168.4.0/22")
	p, rest, ok := s.RemoveFreePrefix(24)
	if !ok || p != pfx("192.168.4.0/24") {
		t.Fatalf("got %v, %v", p, ok)
	}
	wantPrefixes(t, rest, "10.0.0.0/8", "192.168.5.0/24", "192.168.6.0/23")
	if _, _, ok := s.RemoveFreePrefix(7); ok {
		t.Error("a /7 must not fit")
	}
}

func build(t *testing.T, b *IPSetBuilder) *IPSet {
	t.Helper()
	s, err := b.IPSet()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func wantRanges(t *testing.T, s *IPSet, want ...string) {
	t.Helper()
	got := []string{}
	for _, r := range s.Ranges() {
		got = append(got, r.String())
	}
	if !slices.Equal(got, want) {
		t.Errorf("got ranges %v, want %v", got, want)
	}
}

func wantPrefixes(t *testing.T, s *IPSet, want ...string) {
	t.Helper()
	got := []string{}
	for _, p := range s.Prefixes() {
		got = append(got, p.String())
	}
	if !slices.Equal(got, want) {
		t.Errorf("got prefixes %v, want %v", got, want)
	}
}

func setOf(t *testing.T, prefixes ...string) *IPSet {
	t.Helper()
	var b IPSetBuilder
	for _, p := range prefixes {
		b.AddPrefix(pfx(p))
	}
	return build(t, &b)
}

func addr(s string) netip.Addr    { return netip.MustParseAddr(s) }
func pfx(s string) netip.Prefix   { return netip.MustParsePrefix(s) }
func rng(s string) netipx.IPRange { return netipx.MustParseIPRange(s) }

// A prefix length above the length of the address gives a prefix that is
// not valid and a copy of s. netipx does the same.
func TestRemoveFreePrefixLengthOutOfRange(t *testing.T) {
	s := setOf(t, "10.0.0.0/8")
	p, rest, ok := s.RemoveFreePrefix(200)
	if !ok || p.IsValid() || !rest.Equal(s) {
		t.Errorf("got %v, %v, %v", p, rest.Ranges(), ok)
	}
	// A caller can write to the new set, so it must not be s.
	if rest == s {
		t.Error("the new set is the receiver, want a copy")
	}
}

// The builder merges a large set at once and keeps the ranges of a small
// set for later. This test mixes both kinds with single adds and removes
// and checks the result against netipx.
func TestSetOpsOfMixedSizesMatchNetipx(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 12))
	randomRange := func() netipx.IPRange {
		from := rng.Uint32N(1 << 20)
		to := from + rng.Uint32N(64)
		if rng.IntN(4) == 0 {
			return netipx.IPRangeFrom(
				netip.AddrFrom16([16]byte{0: 0xfd, 13: byte(from >> 16), 14: byte(from >> 8), 15: byte(from)}),
				netip.AddrFrom16([16]byte{0: 0xfd, 13: byte(to >> 16), 14: byte(to >> 8), 15: byte(to)}),
			)
		}
		return netipx.IPRangeFrom(
			netip.AddrFrom4([4]byte{10, byte(from >> 16), byte(from >> 8), byte(from)}),
			netip.AddrFrom4([4]byte{10, byte(to >> 16), byte(to >> 8), byte(to)}),
		)
	}
	sets := func(n int) (*IPSet, *netipx.IPSet) {
		var ours IPSetBuilder
		var ref netipx.IPSetBuilder
		for range n {
			r := randomRange()
			ours.AddRange(r)
			ref.AddRange(r)
		}
		got, _ := ours.IPSet()
		want, _ := ref.IPSet()
		return got, want
	}

	var ours IPSetBuilder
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
			ref.AddRange(r)
		case 4:
			ours.RemoveRange(r)
			ref.RemoveRange(r)
		}
		if step%50 != 49 {
			continue
		}
		g, _ := ours.IPSet()
		w, _ := ref.IPSet()
		if !slices.Equal(g.Ranges(), w.Ranges()) {
			t.Fatalf("step %d: the ranges differ from netipx", step)
		}
	}
}

// Ranges converts IPv6 boundaries in chunks. This set has more ranges than
// one chunk, a range that ends where the low 64 bits wrap, and a range that
// ends at the highest address.
func TestRangesOfLargeIPv6Set(t *testing.T) {
	var ours IPSetBuilder
	var ref netipx.IPSetBuilder
	add := func(r netipx.IPRange) {
		ours.AddRange(r)
		ref.AddRange(r)
	}
	for i := range 1000 {
		ip := netip.AddrFrom16([16]byte{0: 0xfd, 13: byte(i >> 8), 14: byte(i)})
		add(netipx.IPRangeFrom(ip, ip.Next().Next()))
	}
	add(rng("fe00::-fe00::ffff:ffff:ffff:ffff"))
	add(rng("ffff::-ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"))
	add(rng("10.0.0.0-10.0.0.9"))
	add(rng("255.0.0.0-255.255.255.255"))
	got, want := build(t, &ours), ref.IPSet
	w, _ := want()
	if !slices.Equal(got.Ranges(), w.Ranges()) {
		t.Errorf("got %d ranges that differ from the %d of netipx", len(got.Ranges()), len(w.Ranges()))
	}
}
