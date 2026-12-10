package netipz

import (
	"math"
	"net/netip"
	"slices"

	"github.com/oschwald/netipz/internal/layout"
)

// IPSet is an immutable set of IP addresses. Make one with IPSetBuilder.
//
// The zero value is the empty set. An IPSet is safe for use from many
// goroutines at the same time.
type IPSet struct {
	v4 layout.Jump4
	v6 layout.Jump6
}

// Ranges returns the set as a sorted list of ranges, IPv4 first. No two
// ranges overlap or touch, so no shorter list exists.
func (s *IPSet) Ranges() []IPRange {
	b4, b6 := s.v4.Bounds(), s.v6.Bounds()
	out := make([]IPRange, 0, (len(b4)+1)/2+(len(b6)+1)/2)

	for i := 0; i+1 < len(b4); i += 2 {
		out = append(out, IPRange{from: layout.Addr4(b4[i]), to: layout.Addr4(b4[i+1] - 1)})
	}
	// A boundary with no end boundary starts a range that ends at the
	// highest address.
	if len(b4)&1 == 1 {
		out = append(out, IPRange{from: layout.Addr4(b4[len(b4)-1]), to: layout.Addr4(math.MaxUint32)})
	}

	for pairs := b6[:len(b6)&^1]; len(pairs) > 0; {
		n := min(len(pairs), layout.SpanChunk)
		var addrs [layout.SpanChunk]netip.Addr
		layout.SpanAddrs6(&addrs, pairs[:n])
		for i := 0; i < n; i += 2 {
			out = append(out, IPRange{from: addrs[i], to: addrs[i+1]})
		}
		pairs = pairs[n:]
	}
	if len(b6)&1 == 1 {
		highest := layout.U128{Hi: math.MaxUint64, Lo: math.MaxUint64}
		out = append(out, IPRange{from: layout.Addr6(b6[len(b6)-1]), to: layout.Addr6(highest)})
	}
	return out
}

// Prefixes returns the set as a sorted list of prefixes, IPv4 first. No
// shorter list of prefixes covers exactly the set.
func (s *IPSet) Prefixes() []netip.Prefix {
	ranges := s.Ranges()
	out := make([]netip.Prefix, 0, len(ranges))
	for _, r := range ranges {
		out = r.AppendPrefixes(out)
	}
	return out
}

// Equal reports whether s and o hold the same addresses.
func (s *IPSet) Equal(o *IPSet) bool {
	return slices.Equal(s.v4.Bounds(), o.v4.Bounds()) && slices.Equal(s.v6.Bounds(), o.v6.Bounds())
}

// Contains reports whether ip is in s. The set holds no zones, so an address
// with a zone is never in it. An IPv4-mapped IPv6 address is an IPv6
// address.
func (s *IPSet) Contains(ip netip.Addr) bool {
	if ip.Is4() {
		return s.v4.Contains(layout.Key4(ip))
	}
	k, ok := layout.Key6NoZone(ip)
	return ok && s.v6.Contains(k)
}

// ContainsRange reports whether every address of r is in s. It reports false
// if r is not valid.
func (s *IPSet) ContainsRange(r IPRange) bool {
	if !r.IsValid() {
		return false
	}
	if r.from.Is4() {
		sp := span4(r)
		return layout.ContainsSpan4(s.v4.Bounds(), sp.From, sp.To)
	}
	sp := span6(r)
	return layout.ContainsSpan6(s.v6.Bounds(), sp.From, sp.To)
}

// ContainsPrefix reports whether every address of p is in s.
func (s *IPSet) ContainsPrefix(p netip.Prefix) bool {
	return s.ContainsRange(RangeOfPrefix(p))
}

// Overlaps reports whether s and b share an address.
func (s *IPSet) Overlaps(b *IPSet) bool {
	a4, a6 := s.v4.Bounds(), s.v6.Bounds()
	// netipx does not read b if s is empty, so a nil b is not an error
	// there.
	if len(a4)+len(a6) == 0 {
		return false
	}
	return layout.Overlaps4(a4, b.v4.Bounds()) || layout.Overlaps6(a6, b.v6.Bounds())
}

// OverlapsRange reports whether at least one address of r is in s.
func (s *IPSet) OverlapsRange(r IPRange) bool {
	if !r.IsValid() {
		return false
	}
	if r.from.Is4() {
		sp := span4(r)
		return layout.OverlapsSpan4(s.v4.Bounds(), sp.From, sp.To)
	}
	sp := span6(r)
	return layout.OverlapsSpan6(s.v6.Bounds(), sp.From, sp.To)
}

// OverlapsPrefix reports whether at least one address of p is in s.
func (s *IPSet) OverlapsPrefix(p netip.Prefix) bool {
	return s.OverlapsRange(RangeOfPrefix(p))
}

// RemoveFreePrefix takes a prefix of length bitLen out of s. It returns the
// prefix and a new set without it. s does not change.
//
// ok is false if no prefix of that length fits in s. newSet is s in that
// case.
//
// If bitLen is above the address length of the block that the method
// picks, ok is true, p is not valid and newSet is a copy of s. netipx
// returns the same values, so a loop must also stop when p.IsValid is
// false.
func (s *IPSet) RemoveFreePrefix(bitLen uint8) (p netip.Prefix, newSet *IPSet, ok bool) {
	// Cut the new prefix from the smallest block that has room for it. If
	// several blocks have that size, use the lowest. netipx makes the same
	// choice, and callers can depend on it.
	var block netip.Addr
	blockBits := -1
	for _, candidate := range s.Prefixes() {
		if candidate.Bits() <= int(bitLen) && candidate.Bits() > blockBits {
			block, blockBits = candidate.Addr(), candidate.Bits()
		}
	}
	if blockBits < 0 {
		return p, s, false
	}

	// A bitLen above the length of the address gives a prefix that is not
	// valid. No address leaves the set then. netipx does the same.
	p = netip.PrefixFrom(block, int(bitLen))
	if !p.IsValid() {
		// netipx returns a new set here, and a caller can write to it.
		same := *s
		return p, &same, true
	}
	return p, s.without(p), true
}

// without returns s with every address of p taken out. p must be valid.
func (s *IPSet) without(p netip.Prefix) *IPSet {
	ip, hostBits := p.Addr(), p.Addr().BitLen()-p.Bits()
	if ip.Is4() {
		from := layout.Key4(ip)
		cut := layout.FromSpans4([]layout.Span[uint32]{{From: from, To: from | (uint32(1)<<hostBits - 1)}})
		v4 := layout.Merge4(s.v4.Bounds(), cut, layout.Subtract)
		return &IPSet{v4: *layout.NewJump4(v4), v6: s.v6}
	}
	from := layout.Key6(ip)
	to := from
	if hostBits >= 64 {
		to.Hi |= uint64(1)<<(hostBits-64) - 1
		to.Lo = ^uint64(0)
	} else {
		to.Lo |= uint64(1)<<hostBits - 1
	}
	cut := layout.FromSpans6([]layout.Span[layout.U128]{{From: from, To: to}})
	v6 := layout.Merge6(s.v6.Bounds(), cut, layout.Subtract)
	return &IPSet{v4: s.v4, v6: *layout.NewJump6(v6)}
}

func newIPSet(v4 []uint32, v6 []layout.U128) *IPSet {
	return &IPSet{v4: *layout.NewJump4(v4), v6: *layout.NewJump6(v6)}
}
