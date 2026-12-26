package netipz

import (
	"encoding/binary"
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

// rangesChunk is the count of IPv6 keys that Ranges converts in one step.
const rangesChunk = 32

// Ranges returns the set as a sorted list of ranges, IPv4 first. No two
// ranges overlap or touch, so no shorter list exists.
func (s *IPSet) Ranges() []IPRange {
	n4, b6 := s.v4.Len(), s.v6.Bounds()
	out := make([]IPRange, (n4+1)/2+(len(b6)+1)/2)
	s.v4.Blocks(func(pos int, base uint32, low []byte) {
		fillRanges4(out[pos/2:], pos, base, low, 8)
	}, func(pos int, keys []uint32) {
		fillRanges4(out[pos/2:], pos, 0, keys, 0)
	})
	if n4&1 != 0 {
		out[n4/2].to = layout.Addr4(math.MaxUint32)
	}
	out6 := out[(n4+1)/2:]

	if len(b6) > 1 {
		// The buffer is outside the loop, so the stack gets its zeros
		// once, and not at all for a set with no IPv6 range.
		var buf [rangesChunk][16]byte
		for pairs := b6[:len(b6)&^1]; len(pairs) > 0; {
			n := min(len(pairs), rangesChunk)
			for i := 0; i < n; i += 2 {
				from, to := pairs[i], pairs[i+1]
				// to is the first key after the range.
				if to.Lo == 0 {
					to.Hi--
				}
				to.Lo--
				binary.BigEndian.PutUint64(buf[i][:8], from.Hi)
				binary.BigEndian.PutUint64(buf[i][8:], from.Lo)
				binary.BigEndian.PutUint64(buf[i+1][:8], to.Hi)
				binary.BigEndian.PutUint64(buf[i+1][8:], to.Lo)
			}
			for i := range n / 2 {
				out6[i].from = netip.AddrFrom16(buf[2*i])
				out6[i].to = netip.AddrFrom16(buf[2*i+1])
			}
			pairs, out6 = pairs[n:], out6[n/2:]
		}
	}
	if len(b6)&1 == 1 {
		highest := layout.U128{Hi: math.MaxUint64, Lo: math.MaxUint64}
		out6[0].from = layout.Addr6(b6[len(b6)-1])
		out6[0].to = layout.Addr6(highest)
	}
	return out
}

// A block that starts at an odd index closes the previous block's last range.
// Write pairs directly to the result to avoid copying an IPRange per pair.
func fillRanges4[K byte | uint32](dst []IPRange, pos int, base uint32, keys []K, shift uint) {
	if pos&1 != 0 {
		dst[0].to = layout.Addr4((base | uint32(keys[0])<<shift) - 1)
		dst = dst[1:]
		keys = keys[1:]
	}
	for i := range len(keys) / 2 {
		dst[i].from = layout.Addr4(base | uint32(keys[2*i])<<shift)
		dst[i].to = layout.Addr4((base | uint32(keys[2*i+1])<<shift) - 1)
	}
	if len(keys)&1 != 0 {
		dst[len(keys)/2].from = layout.Addr4(base | uint32(keys[len(keys)-1])<<shift)
	}
}

// Prefixes returns the set as a sorted list of prefixes, IPv4 first. No
// shorter list of prefixes covers exactly the set.
func (s *IPSet) Prefixes() []netip.Prefix {
	b4, b6 := s.v4.Bounds(), s.v6.Bounds()
	out := make([]netip.Prefix, 0, (len(b4)+1)/2+(len(b6)+1)/2)
	for i := 0; i < len(b4); i += 2 {
		from, to := span4At(b4, i)
		out = appendPrefixes(out, from, to, true)
	}
	for i := 0; i < len(b6); i += 2 {
		from, to := span6At(b6, i)
		out = appendPrefixes(out, from, to, false)
	}
	return out
}

// Equal reports whether s and o hold the same addresses.
func (s *IPSet) Equal(o *IPSet) bool {
	return s.v4.Equal(&o.v4) && slices.Equal(s.v6.Bounds(), o.v6.Bounds())
}

// Contains reports whether ip is in s. The set holds no zones, so an address
// with a zone is never in it. An IPv4-mapped IPv6 address is an IPv6
// address.
func (s *IPSet) Contains(ip netip.Addr) bool {
	if ip.Is4() {
		return s.v4.Contains(layout.Key4(ip))
	}
	// This is the body of layout.Key6NoZone. The compiler does not inline
	// that function, and the call cost 5% of an IPv6 lookup.
	b := ip.AsSlice()
	if len(b) != 16 || ip.Zone() != "" {
		return false
	}
	return s.v6.Contains(
		layout.U128{Hi: binary.BigEndian.Uint64(b), Lo: binary.BigEndian.Uint64(b[8:])},
	)
}

// ContainsRange reports whether every address of r is in s. It reports false
// if r is not valid.
func (s *IPSet) ContainsRange(r IPRange) bool {
	if !r.IsValid() {
		return false
	}
	if r.from.Is4() {
		sp := span4(r)
		return s.v4.ContainsSpan(sp.From, sp.To)
	}
	sp := span6(r)
	return s.v6.ContainsSpan(sp.From, sp.To)
}

// ContainsPrefix reports whether every address of p is in s. It ignores
// host bits in p, and it reports false if p is not valid.
func (s *IPSet) ContainsPrefix(p netip.Prefix) bool {
	if !p.IsValid() {
		return false
	}
	if p.Addr().Is4() {
		return s.v4.ContainsSpan(prefixKeys4(p))
	}
	return s.v6.ContainsSpan(prefixKeys6(p))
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

// OverlapsRange reports whether at least one address of r is in s. It
// reports false if r is not valid.
func (s *IPSet) OverlapsRange(r IPRange) bool {
	if !r.IsValid() {
		return false
	}
	if r.from.Is4() {
		sp := span4(r)
		return s.v4.OverlapsSpan(sp.From, sp.To)
	}
	sp := span6(r)
	return s.v6.OverlapsSpan(sp.From, sp.To)
}

// OverlapsPrefix reports whether at least one address of p is in s. It
// ignores host bits in p, and it reports false if p is not valid.
func (s *IPSet) OverlapsPrefix(p netip.Prefix) bool {
	if !p.IsValid() {
		return false
	}
	if p.Addr().Is4() {
		return s.v4.OverlapsSpan(prefixKeys4(p))
	}
	return s.v6.OverlapsSpan(prefixKeys6(p))
}

// RemoveFreePrefix takes a prefix of length bitLen out of s. It returns the
// prefix and a new set without it. s does not change.
//
// ok is false if no prefix of that length fits in s. newSet is s in that
// case.
//
// An IPv4 block has no prefix with a bitLen above 32, and no block has one
// with a bitLen above 128. netipx can return ok and a prefix that is not
// valid for such a bitLen.
func (s *IPSet) RemoveFreePrefix(bitLen uint8) (p netip.Prefix, newSet *IPSet, ok bool) {
	// Cut the new prefix from the smallest block that has room for it. If
	// several blocks have that size, use the lowest. Among the blocks that
	// can hold bitLen, netipx makes the same choice, and callers can depend
	// on it.
	var block layout.U128
	blockIs4, bestBits := false, -1
	// consider looks at each prefix that covers the keys from next to end.
	consider := func(next, end layout.U128, is4 bool, addrBits int) {
		for {
			hostBits := blockBits(next, end)
			if bits := addrBits - hostBits; bits <= int(bitLen) && bits > bestBits {
				block, blockIs4, bestBits = next, is4, bits
			}
			last := or128(next, lowBits(hostBits))
			if last == end {
				return
			}
			next = add128(last, layout.U128{Lo: 1})
		}
	}
	if bitLen <= 32 {
		b4 := s.v4.Bounds()
		for i := 0; i < len(b4); i += 2 {
			from, to := span4At(b4, i)
			consider(from, to, true, 32)
		}
	}
	if bitLen <= 128 {
		b6 := s.v6.Bounds()
		for i := 0; i < len(b6); i += 2 {
			from, to := span6At(b6, i)
			consider(from, to, false, 128)
		}
	}
	if bestBits < 0 {
		return p, s, false
	}

	p = netip.PrefixFrom(keyPrefix(block, 0, blockIs4).Addr(), int(bitLen))
	return p, s.without(p), true
}

// span4At returns the first and the last key of the range that starts at
// b[i]. The keys are in the low 32 bits.
func span4At(b []uint32, i int) (from, to layout.U128) {
	last := uint32(math.MaxUint32)
	if i+1 < len(b) {
		last = b[i+1] - 1
	}
	return layout.U128{Lo: uint64(b[i])}, layout.U128{Lo: uint64(last)}
}

// span6At is span4At for IPv6 keys.
func span6At(b []layout.U128, i int) (from, to layout.U128) {
	if i+1 == len(b) {
		return b[i], layout.U128{Hi: math.MaxUint64, Lo: math.MaxUint64}
	}
	return b[i], sub128(b[i+1], layout.U128{Lo: 1})
}

// prefixKeys4 returns the first and the last key of p. p must be a valid
// IPv4 prefix. The keys come from integer math. A prefix that goes to a
// range of two Addr values and back to keys takes twice the time.
func prefixKeys4(p netip.Prefix) (from, to uint32) {
	host := uint32(1)<<(32-p.Bits()) - 1
	from = layout.Key4(p.Addr()) &^ host
	return from, from | host
}

// prefixKeys6 is prefixKeys4 for an IPv6 prefix.
func prefixKeys6(p netip.Prefix) (from, to layout.U128) {
	host := lowBits(128 - p.Bits())
	k := layout.Key6(p.Addr())
	from = layout.U128{Hi: k.Hi &^ host.Hi, Lo: k.Lo &^ host.Lo}
	return from, or128(from, host)
}

// without returns s with every address of p taken out. p must be valid.
func (s *IPSet) without(p netip.Prefix) *IPSet {
	if p.Addr().Is4() {
		from, to := prefixKeys4(p)
		cut := layout.FromSpans4([]layout.Span[uint32]{{From: from, To: to}})
		v4 := layout.Merge4(s.v4.Bounds(), cut, layout.Subtract)
		return &IPSet{v4: *layout.NewJump4(v4), v6: s.v6}
	}
	from, to := prefixKeys6(p)
	cut := layout.FromSpans6([]layout.Span[layout.U128]{{From: from, To: to}})
	v6 := layout.Merge6(s.v6.Bounds(), cut, layout.Subtract)
	return &IPSet{v4: s.v4, v6: *layout.NewJump6(v6)}
}

func newIPSet(v4 []uint32, v6 []layout.U128) *IPSet {
	return &IPSet{v4: *layout.NewJump4(v4), v6: *layout.NewJump6(v6)}
}
