package conformance

import (
	"net/netip"
	"slices"
	"testing"

	"go4.org/netipx"

	"github.com/oschwald/netipz"
)

// FuzzAgainstNetipx applies the operations that the input encodes to a
// builder of this package and to a netipx builder, then checks that every
// read-out and query gives the same result.
//
//nolint:maintidx // One fuzz target runs every operation on one builder.
func FuzzAgainstNetipx(f *testing.F) {
	// Together the seeds use each of the 12 operations at least once.
	f.Add([]byte{0, 0x01, 0x02, 1, 0x03, 0x00, 24, 2, 0x05, 0x10, 0x05, 0x80, 3, 0x01, 0x02})
	f.Add([]byte{1, 0x60, 0x00, 123, 4, 0x61, 0x00, 128, 5, 0x62, 0x00, 0x62, 0xff, 6})
	f.Add([]byte{6, 7, 0, 0xb0, 0, 0, 0xc0, 0, 8, 2, 0x00, 0x00, 0x0f, 0xff, 0xd0, 0, 0xe0, 0, 0})
	f.Add([]byte{1, 0x00, 0x00, 20, 9, 1, 0x02, 0x00, 0x03, 0xff, 0, 10, 0, 0x01, 0x00, 0x01, 0x80})
	f.Add(
		[]byte{
			2,
			0x09,
			0x10,
			0x01,
			0x10,
			2,
			0x01,
			0x00,
			0x60,
			0x00,
			0,
			0xf0,
			0,
			1,
			0x10,
			0x07,
			3,
			11,
			0xe0,
			1,
		},
	)
	f.Add(
		[]byte{
			2,
			0x01,
			0x00,
			0x01,
			0xff,
			10,
			0,
			0x01,
			0x40,
			0x01,
			0x80,
			1,
			0xf0,
			0,
			140,
			11,
			7,
			0,
			0x02,
			0x02,
		},
	)

	universe := fuzzUniverse()
	f.Fuzz(func(t *testing.T, data []byte) {
		d := &fuzzInput{data: data}
		ours, ref := new(netipz.IPSetBuilder), new(netipx.IPSetBuilder)
		otherOurs, otherRef := new(netipz.IPSet), new(netipx.IPSet)
		for len(d.data) > 0 {
			switch d.byte() % 12 {
			case 0:
				ip := d.addr()
				ours.Add(ip)
				ref.Add(ip)
			case 1:
				p := d.prefix()
				ours.AddPrefix(p)
				ref.AddPrefix(p)
			case 2:
				r := d.ipRange()
				ours.AddRange(r)
				ref.AddRange(refRange(r))
			case 3:
				ip := d.addr()
				ours.Remove(ip)
				ref.Remove(ip)
			case 4:
				p := d.prefix()
				ours.RemovePrefix(p)
				ref.RemovePrefix(p)
			case 5:
				r := d.ipRange()
				ours.RemoveRange(r)
				ref.RemoveRange(refRange(r))
			case 6:
				ours.Complement()
				ref.Complement()
			case 7:
				// A clone has no errors, so compare them first.
				fuzzSameSet(t, "the set before a clone", ours, ref)
				ours, ref = ours.Clone(), ref.Clone()
			case 8:
				otherOurs, otherRef = d.set(t)
				ours.AddSet(otherOurs)
				ref.AddSet(otherRef)
			case 9:
				otherOurs, otherRef = d.set(t)
				ours.RemoveSet(otherOurs)
				ref.RemoveSet(otherRef)
			case 10:
				otherOurs, otherRef = d.set(t)
				ours.Intersect(otherOurs)
				ref.Intersect(otherRef)
			default:
				// A set in the middle of the operations must not change
				// what the builder does next.
				fuzzSameSet(t, "a set in the middle", ours, ref)
			}
		}

		got, want := fuzzSameSet(t, "the result", ours, ref)
		if g, w := got.Prefixes(), want.Prefixes(); !slices.Equal(g, w) {
			t.Fatalf("Prefixes = %v, netipx has %v", g, w)
		}
		for _, ip := range universe {
			if g, w := got.Contains(ip), want.Contains(ip); g != w {
				t.Fatalf("Contains(%v) = %v, netipx has %v. Ranges: %v", ip, g, w, want.Ranges())
			}
		}

		// The rest of the input is gone by now, so the queries come from
		// a second pass over the input.
		q := &fuzzInput{data: data}
		for range 8 {
			r, p := q.ipRange(), q.prefix()
			// netipx can report true for a range that is not valid. This
			// package reports false.
			wantContains := r.IsValid() && want.ContainsRange(refRange(r))
			if g := got.ContainsRange(r); g != wantContains {
				t.Fatalf(
					"ContainsRange(%v) = %v, want %v. Ranges: %v",
					r,
					g,
					wantContains,
					want.Ranges(),
				)
			}
			if g, w := got.OverlapsRange(r), want.OverlapsRange(refRange(r)); g != w {
				t.Fatalf(
					"OverlapsRange(%v) = %v, netipx has %v. Ranges: %v",
					r,
					g,
					w,
					want.Ranges(),
				)
			}
			if g, w := got.ContainsPrefix(p), want.ContainsPrefix(p); g != w {
				t.Fatalf(
					"ContainsPrefix(%v) = %v, netipx has %v. Ranges: %v",
					p,
					g,
					w,
					want.Ranges(),
				)
			}
			if g, w := got.OverlapsPrefix(p), want.OverlapsPrefix(p); g != w {
				t.Fatalf(
					"OverlapsPrefix(%v) = %v, netipx has %v. Ranges: %v",
					p,
					g,
					w,
					want.Ranges(),
				)
			}
		}

		if g, w := got.Equal(otherOurs), want.Equal(otherRef); g != w {
			t.Fatalf("Equal = %v, netipx has %v", g, w)
		}
		if g, w := got.Overlaps(otherOurs), want.Overlaps(otherRef); g != w {
			t.Fatalf("Overlaps = %v, netipx has %v", g, w)
		}
		if g, w := otherOurs.Overlaps(got), otherRef.Overlaps(want); g != w {
			t.Fatalf("Overlaps with the sets swapped = %v, netipx has %v", g, w)
		}

		for _, bits := range []uint8{0, 8, 24, 31, 32, 33, 64, 128, 200} {
			p, rest, ok := got.RemoveFreePrefix(bits)
			wantP, wantRest, wantOK := removeFreePrefix(t, want, bits)
			if p != wantP || ok != wantOK {
				t.Fatalf(
					"RemoveFreePrefix(%d) = %v, %v, want %v, %v",
					bits,
					p,
					ok,
					wantP,
					wantOK,
				)
			}
			fuzzSameRanges(t, "the rest after RemoveFreePrefix", rest, wantRest)
			// A caller can write to the new set, so it matters whether
			// the set is the receiver.
			if (rest == got) != (wantRest == want) {
				t.Fatalf(
					"RemoveFreePrefix(%d): the new set is the receiver = %v, want %v",
					bits,
					rest == got,
					wantRest == want,
				)
			}
		}
	})
}

// removeFreePrefix returns the result of netipx, except where netipx
// returns ok and a prefix that is not valid. This package skips the IPv4
// blocks there, and no block fits a length above 128.
func removeFreePrefix(
	t *testing.T,
	s *netipx.IPSet,
	bits uint8,
) (netip.Prefix, *netipx.IPSet, bool) {
	t.Helper()
	p, rest, ok := s.RemoveFreePrefix(bits)
	if !ok || p.IsValid() {
		return p, rest, ok
	}
	if bits > 128 {
		return netip.Prefix{}, s, false
	}
	var b netipx.IPSetBuilder
	b.AddSet(s)
	b.RemovePrefix(netip.MustParsePrefix("0.0.0.0/0"))
	only6, err := b.IPSet()
	if err != nil {
		t.Fatal(err)
	}
	if p, _, ok = only6.RemoveFreePrefix(bits); !ok {
		return netip.Prefix{}, s, false
	}
	b.AddSet(s)
	b.RemovePrefix(p)
	rest, err = b.IPSet()
	if err != nil {
		t.Fatal(err)
	}
	return p, rest, true
}

// fuzzInput reads values from fuzz data. A read past the end gives zeros.
type fuzzInput struct{ data []byte }

func (d *fuzzInput) byte() byte {
	if len(d.data) == 0 {
		return 0
	}
	b := d.data[0]
	d.data = d.data[1:]
	return b
}

// addr returns an address from a small universe, so that the operations of
// one input often touch the same addresses.
func (d *fuzzInput) addr() netip.Addr {
	x, y := d.byte(), d.byte()
	switch kind := x >> 4; {
	case kind < 6:
		return netip.AddrFrom4([4]byte{10, 0, x & 15, y})
	case kind < 11:
		return netip.AddrFrom16([16]byte{0: 0xfd, 14: x & 15, 15: y})
	case kind == 11:
		return netip.MustParseAddr("0.0.0.0")
	case kind == 12:
		return netip.MustParseAddr("255.255.255.255")
	case kind == 13:
		return netip.IPv6Unspecified()
	case kind == 14:
		return []netip.Addr{
			netip.MustParseAddr("ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"),
			netip.MustParseAddr("::ffff:10.0.0.1"),
			netip.MustParseAddr("fd00::1%eth0"),
		}[y%3]
	}
	return netip.Addr{}
}

// prefix returns a prefix. It can have host bits set, and its length can
// be out of range.
func (d *fuzzInput) prefix() netip.Prefix {
	ip := d.addr()
	return netip.PrefixFrom(ip, int(d.byte()%136)-3)
}

// ipRange returns a range. It can have From after To and can mix address
// families.
func (d *fuzzInput) ipRange() netipz.IPRange {
	return netipz.IPRangeFrom(d.addr(), d.addr())
}

// set returns the same small set for this package and for netipx.
func (d *fuzzInput) set(t *testing.T) (*netipz.IPSet, *netipx.IPSet) {
	var ours netipz.IPSetBuilder
	var ref netipx.IPSetBuilder
	n := d.byte()
	for range 1 + n%3 {
		r := d.ipRange()
		ours.AddRange(r)
		ref.AddRange(refRange(r))
	}
	if n&0x80 != 0 {
		ours.Complement()
		ref.Complement()
	}
	return fuzzSameSet(t, "the second set", &ours, &ref)
}

// fuzzSameSet builds a set from each builder. The two calls must agree on
// whether the builder had input that was not valid, and on the ranges.
func fuzzSameSet(
	t *testing.T, what string, ours *netipz.IPSetBuilder, ref *netipx.IPSetBuilder,
) (*netipz.IPSet, *netipx.IPSet) {
	t.Helper()
	got, err := ours.IPSet()
	want, wantErr := ref.IPSet()
	if (err == nil) != (wantErr == nil) {
		t.Fatalf("%s: IPSet error = %v, netipx error = %v", what, err, wantErr)
	}
	fuzzSameRanges(t, what, got, want)
	return got, want
}

func fuzzSameRanges(t *testing.T, what string, got *netipz.IPSet, want *netipx.IPSet) {
	t.Helper()
	if g, w := got.Ranges(), want.Ranges(); !sameRanges(g, w) {
		t.Fatalf("%s has the ranges %v, want %v", what, g, w)
	}
}

// fuzzUniverse returns every address that fuzzInput.addr can return.
func fuzzUniverse() []netip.Addr {
	var out []netip.Addr
	for x := range 256 {
		for y := range 256 {
			d := fuzzInput{data: []byte{byte(x), byte(y)}}
			out = append(out, d.addr())
		}
	}
	slices.SortFunc(out, netip.Addr.Compare)
	return slices.Compact(out)
}
