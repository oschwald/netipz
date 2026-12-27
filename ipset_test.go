package netipz

import (
	"net/netip"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/oschwald/netipz/internal/layout"
)

func TestBuilderOrder(t *testing.T) {
	var b IPSetBuilder
	b.AddPrefix(pfx("10.0.0.0/8"))
	b.RemovePrefix(pfx("10.1.0.0/16"))
	b.AddPrefix(pfx("10.1.2.0/24"))
	wantRanges(
		t,
		build(t, &b),
		"10.0.0.0-10.0.255.255",
		"10.1.2.0-10.1.2.255",
		"10.2.0.0-10.255.255.255",
	)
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
	b.AddRange(IPRange{})
	b.AddRange(IPRangeFrom(addr("10.0.0.2"), addr("10.0.0.1")))
	b.AddRange(IPRangeFrom(addr("10.0.0.1"), addr("::1")))
	b.Remove(netip.Addr{})
	b.RemovePrefix(netip.Prefix{})
	b.RemoveRange(IPRange{})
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

// IPRangeFrom drops the zone, so an address with a zone goes in as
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
	if len(b.pending4) != 1 || b.pendingRemove4 {
		t.Errorf(
			"the builder has %d pending ranges, remove = %v",
			len(b.pending4),
			b.pendingRemove4,
		)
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
		t.Errorf(
			"the builder keeps room for %d and %d pending ranges",
			cap(b.pending4),
			cap(b.pending6),
		)
	}
}

// netipx returns false for a nil argument if the receiver is empty.
func TestOverlapsNilOnEmptySet(t *testing.T) {
	if new(IPSet).Overlaps(nil) {
		t.Error("an empty set overlaps nothing")
	}
}

func TestOverlapsCompactSets(t *testing.T) {
	var a, b IPSetBuilder
	// The complement drops the boundary at zero. Include one extra /24
	// so it still has enough boundaries for the IPv4 bitmap.
	for i := 0; i <= 1<<17; i += 2 {
		ip := netip.AddrFrom4([4]byte{byte(i >> 16), byte(i >> 8), byte(i), 0})
		a.AddPrefix(netip.PrefixFrom(ip, 24))
	}
	for i := 0; i < 1<<16; i += 2 {
		ip := netip.AddrFrom16([16]byte{0x20, 1, 0, 1, byte(i >> 8), byte(i)})
		b.AddPrefix(netip.PrefixFrom(ip, 48))
	}
	v4, v6 := build(t, &a), build(t, &b)
	for _, tc := range []struct {
		left, right *IPSet
		want        bool
	}{
		{v4, &IPSet{}, false},
		{v4, v6, false},
		{v4, v4, true},
		{v4, setOf(t, "0.0.0.0/32"), true},
		{v4, setOf(t, "0.0.1.0/24", "0.0.2.1/32"), true},
		{v4, setOf(t, "0.0.1.0/24", "128.0.0.0/1"), false},
		{v4, setOf(t, "0.0.0.0/0"), true},
		{v6, setOf(t, "2001:1:1::/48", "2001:1:2::1/128"), true},
		{v6, setOf(t, "2001:1:1::/48", "8000::/1"), false},
		{v6, setOf(t, "::/0"), true},
	} {
		check := func() {
			if tc.left.Overlaps(tc.right) != tc.want || tc.right.Overlaps(tc.left) != tc.want {
				t.Fatalf("Overlaps disagrees with expected result %v", tc.want)
			}
		}
		if n := testing.AllocsPerRun(3, check); n != 0 {
			t.Fatalf("Overlaps allocated %v times", n)
		}
	}
	// Both sets use a bitmap for the family under test.
	for _, s := range []*IPSet{v4, v6} {
		var other IPSetBuilder
		other.AddSet(s)
		other.Complement()
		outside := build(t, &other)
		if s.Overlaps(outside) || outside.Overlaps(s) {
			t.Fatal("set overlaps its complement")
		}
		other.Add(s.Ranges()[0].From())
		if !s.Overlaps(build(t, &other)) {
			t.Fatal("missed an overlap at the first address")
		}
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
	s := setOf(
		t,
		"10.0.0.0/8",
		"255.255.255.255/32",
		"fd00::/8",
		"ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff/128",
	)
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

// A lookup must not allocate, also for an address that is never in a set,
// such as one with a long zone.
func TestContainsDoesNotAllocate(t *testing.T) {
	// The key functions put the bytes of the address on the stack only if
	// the compiler inlines netip.Addr.AsSlice. A debugger turns that off.
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, st := range bi.Settings {
			if st.Key == "-gcflags" &&
				slices.Contains(
					strings.FieldsFunc(st.Value, func(r rune) bool { return r == '=' || r == ' ' }),
					"-l",
				) {
				t.Skip(
					"the build has -gcflags=-l, and a lookup allocates if the compiler does not inline",
				)
			}
		}
	}
	s := setOf(t, "10.0.0.0/8", "fe80::/10")
	for _, ip := range []netip.Addr{
		addr("10.1.2.3"), addr("fe80::1"), addr("fe80::1%enp0s31f6"),
		addr("fe80::1%a-zone-that-is-longer-than-an-interface-name"),
		{},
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
	check("ContainsPrefix(fd12::1/16)", s.ContainsPrefix(pfx("fd12::1/16")), true)
	check("ContainsPrefix(0.0.0.0/0)", s.ContainsPrefix(pfx("0.0.0.0/0")), false)
	check("ContainsPrefix(::/0)", s.ContainsPrefix(pfx("::/0")), false)
	check("OverlapsPrefix(0.0.0.0/0)", s.OverlapsPrefix(pfx("0.0.0.0/0")), true)
	check("OverlapsPrefix(::/0)", s.OverlapsPrefix(pfx("::/0")), true)
	check("OverlapsPrefix(10.0.3.9/22)", s.OverlapsPrefix(pfx("10.0.3.9/22")), true)
	check("OverlapsPrefix(fe80::1/64)", s.OverlapsPrefix(pfx("fe80::1/64")), false)
	check("OverlapsPrefix(10.0.0.0/22)", s.OverlapsPrefix(pfx("10.0.0.0/22")), true)
	check("OverlapsPrefix(10.0.2.0/24)", s.OverlapsPrefix(pfx("10.0.2.0/24")), false)
	check("OverlapsPrefix(fc00::/7)", s.OverlapsPrefix(pfx("fc00::/7")), true)
	check("OverlapsPrefix(invalid)", s.OverlapsPrefix(netip.Prefix{}), false)
	check("ContainsRange(10.0.0.5-10.0.1.5)", s.ContainsRange(rng("10.0.0.5-10.0.1.5")), true)
	check("ContainsRange(10.0.0.5-10.0.2.0)", s.ContainsRange(rng("10.0.0.5-10.0.2.0")), false)
	check(
		"ContainsRange(250.0.0.0-255.255.255.255)",
		s.ContainsRange(rng("250.0.0.0-255.255.255.255")),
		true,
	)
	check("OverlapsRange(9.0.0.0-10.0.0.0)", s.OverlapsRange(rng("9.0.0.0-10.0.0.0")), true)
	check(
		"OverlapsRange(9.0.0.0-9.255.255.255)",
		s.OverlapsRange(rng("9.0.0.0-9.255.255.255")),
		false,
	)

	// A range with From after To is not valid. netipx reports true for
	// ContainsRange here. This package reports false.
	reversed := IPRangeFrom(addr("10.0.0.9"), addr("10.0.0.1"))
	check("ContainsRange(reversed)", s.ContainsRange(reversed), false)
	check("OverlapsRange(reversed)", s.OverlapsRange(reversed), false)
	mixed := IPRangeFrom(addr("10.0.0.1"), addr("fd00::1"))
	check("ContainsRange(mixed)", s.ContainsRange(mixed), false)
	check("OverlapsRange(mixed)", s.OverlapsRange(mixed), false)
	check("ContainsRange(zero)", s.ContainsRange(IPRange{}), false)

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

// A block fits a prefix length only if its address family has that many
// bits.
func TestRemoveFreePrefixLengthOfOtherFamily(t *testing.T) {
	tests := []struct {
		set    []string
		bitLen uint8
		want   string // empty if no block fits
		rest   []string
	}{
		// The IPv4 block is the smallest one, but it has no /33 or /64.
		{[]string{"10.0.0.0/24", "fd00::/16"}, 32, "10.0.0.0/32", nil},
		{[]string{"10.0.0.0/24", "fd00::/16"}, 33, "fd00::/33", nil},
		{
			[]string{"10.0.0.0/24", "fd00::/63"},
			64,
			"fd00::/64",
			[]string{"10.0.0.0/24", "fd00:0:0:1::/64"},
		},
		{[]string{"10.0.0.0/24", "fd00::/128"}, 128, "fd00::/128", []string{"10.0.0.0/24"}},
		{[]string{"10.0.0.0/24", "fd00::/65"}, 64, "", nil},
		{[]string{"10.0.0.0/24", "fd00::/16"}, 129, "", nil},
		{[]string{"10.0.0.0/8"}, 33, "", nil},
		{[]string{"0.0.0.0/0", "::/0"}, 255, "", nil},
	}
	for _, tt := range tests {
		s := setOf(t, tt.set...)
		p, rest, ok := s.RemoveFreePrefix(tt.bitLen)
		if tt.want == "" {
			if ok || p != (netip.Prefix{}) || rest != s {
				t.Errorf(
					"%v, length %d: got %v, %v, %v, want no prefix and the receiver",
					tt.set, tt.bitLen, p, rest.Ranges(), ok,
				)
			}
			continue
		}
		if !ok || p != pfx(tt.want) || rest.OverlapsPrefix(p) {
			t.Errorf(
				"%v, length %d: got %v, %v, %v, want %s",
				tt.set, tt.bitLen, p, rest.Ranges(), ok, tt.want,
			)
		}
		if tt.rest != nil {
			wantPrefixes(t, rest, tt.rest...)
		}
	}
}

// A loop that removes prefixes until ok is false must end.
func TestRemoveFreePrefixUntilNotOK(t *testing.T) {
	s := setOf(t, "10.0.0.0/24", "fd00::/62")
	for i := range 4 {
		p, rest, ok := s.RemoveFreePrefix(64)
		if !ok || !p.IsValid() {
			t.Fatalf("removal %d: got %v, %v", i, p, ok)
		}
		s = rest
	}
	if p, _, ok := s.RemoveFreePrefix(64); ok {
		t.Errorf("got %v from a set with no /64", p)
	}
	wantPrefixes(t, s, "10.0.0.0/24")
}

// Ranges has a separate path for the /16s of an IPv4 bitmap.
func TestRangesOfLargeIPv4Set(t *testing.T) {
	var b []uint32
	for h := range uint32(1401) {
		// Each /16 has an odd count of boundaries, so every second /16
		// starts by closing a range. Half of those ranges end at a /16.
		first := uint32(1)
		if h%4 == 1 {
			first = 0
		}
		for i := range uint32(101) {
			b = append(b, (256+h)<<16|(first+2*i)<<8)
		}
	}
	// One boundary inside a /24 puts its /16 on the path for full keys.
	b[101*300+50]++

	s := newIPSet(b, nil)
	s.v4.Blocks(func(_ int, _ uint32, low []byte) {
		if len(low) != 101 {
			t.Fatalf("got a block of %d boundaries, want 101", len(low))
		}
	}, func(_ int, keys []uint32) {
		if len(keys) != 101 {
			t.Fatalf("got %d full keys, want 101", len(keys))
		}
	})
	got := s.Ranges()
	if len(got) != (len(b)+1)/2 {
		t.Fatalf("got %d ranges, want %d", len(got), (len(b)+1)/2)
	}
	last := netip.MustParseAddr("255.255.255.255")
	for i, r := range got {
		to := last
		if 2*i+1 < len(b) {
			to = layout.Addr4(b[2*i+1]).Prev()
		}
		if want := IPRangeFrom(layout.Addr4(b[2*i]), to); r != want {
			t.Fatalf("range %d is %v, want %v", i, r, want)
		}
	}
}

// Ranges converts IPv6 boundaries in chunks. This set has more ranges than
// one chunk, a range that ends where the low 64 bits wrap, and a range that
// ends at the highest address.
func TestRangesOfLargeIPv6Set(t *testing.T) {
	var b IPSetBuilder
	var want []IPRange
	for i := range 1000 {
		ip := netip.AddrFrom16([16]byte{0: 0xfd, 13: byte(i >> 8), 14: byte(i)})
		want = append(want, IPRangeFrom(ip, ip.Next().Next()))
	}
	want = append(
		want,
		rng("fe00::-fe00::ffff:ffff:ffff:ffff"),
		rng("ffff::-ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"),
	)
	for _, r := range want {
		b.AddRange(r)
	}
	if got := build(t, &b).Ranges(); !slices.Equal(got, want) {
		t.Errorf("got %d ranges that differ from the %d that went in", len(got), len(want))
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

func setOf(t *testing.T, prefixes ...string) *IPSet {
	t.Helper()
	var b IPSetBuilder
	for _, p := range prefixes {
		b.AddPrefix(pfx(p))
	}
	return build(t, &b)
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

func addr(s string) netip.Addr  { return netip.MustParseAddr(s) }
func pfx(s string) netip.Prefix { return netip.MustParsePrefix(s) }
func rng(s string) IPRange      { return MustParseIPRange(s) }

// An IPv4 change cannot affect an IPv6 change, so a switch from add to
// remove in one family must not merge the pending ranges of the other.
func TestOtherFamilyDoesNotFlush(t *testing.T) {
	var b IPSetBuilder
	b.Add(addr("2001:db8::1"))
	b.Add(addr("192.0.2.1"))
	b.Remove(addr("192.0.2.1"))
	b.Add(addr("2001:db8::2"))
	if len(b.pending6) != 2 {
		t.Errorf("the builder has %d pending IPv6 ranges, want 2", len(b.pending6))
	}
	b.Add(addr("192.0.2.2"))
	b.Remove(addr("2001:db8::2"))
	wantRanges(t, build(t, &b), "192.0.2.2-192.0.2.2", "2001:db8::1-2001:db8::1")
}
