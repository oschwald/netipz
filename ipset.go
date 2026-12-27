package netipz

import (
	"encoding/binary"
	"math"
	"net/netip"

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
	n4, n6 := s.v4.Len(), s.v6.Len()
	out := make([]IPRange, (n4+1)/2+(n6+1)/2)
	s.v4.Blocks(func(pos int, base uint32, low []byte) {
		fillAligned4(out[pos/2:], pos, base, low)
	}, func(pos int, keys []uint32) {
		fillRanges4(out[pos/2:], pos, keys)
	})
	if n4&1 != 0 {
		out[n4/2].to = layout.Addr4(math.MaxUint32)
	}
	out6 := out[(n4+1)/2:]
	s.v6.Blocks(func(pos int, base uint64, low []uint32) {
		fillRanges6(out6[pos/2:], pos, base, low, nil)
	}, func(pos int, keys []layout.U128) {
		fillRanges6(out6[pos/2:], pos, 0, nil, keys)
	})
	if n6&1 != 0 {
		out6[n6/2].to = layout.Addr6(layout.U128{Hi: math.MaxUint64, Lo: math.MaxUint64})
	}
	return out
}

// A block that starts at an odd index closes the previous block's last range.
// Assign both endpoints together so Go can combine their write barriers.
func fillRanges4(dst []IPRange, pos int, keys []uint32) {
	if pos&1 != 0 {
		dst[0].to = layout.Addr4(keys[0] - 1)
		dst = dst[1:]
		keys = keys[1:]
	}
	for i := range len(keys) / 2 {
		dst[i].from, dst[i].to = layout.Addr4(keys[2*i]), layout.Addr4(keys[2*i+1]-1)
	}
	if len(keys)&1 != 0 {
		dst[len(keys)/2].from = layout.Addr4(keys[len(keys)-1])
	}
}

// Within a /16, build /24 endpoints directly from the third octet.
func fillAligned4(dst []IPRange, pos int, base uint32, low []byte) {
	if pos&1 != 0 {
		// The range can end in an earlier /16.
		dst[0].to = layout.Addr4((base | uint32(low[0])<<8) - 1)
		dst = dst[1:]
		low = low[1:]
	}
	a, b := byte(base>>24), byte(base>>16)
	for i := range len(low) / 2 {
		// The second offset is above the first, so it is never zero.
		dst[i].from, dst[i].to = netip.AddrFrom4([4]byte{a, b, low[2*i], 0}),
			netip.AddrFrom4([4]byte{a, b, low[2*i+1] - 1, 255})
	}
	if len(low)&1 != 0 {
		dst[len(low)/2].from = netip.AddrFrom4([4]byte{a, b, low[len(low)-1], 0})
	}
}

// fillRanges6 converts either /48 offsets or full IPv6 keys. Write
// both words of each address before loading the 16 bytes as a unit.
func fillRanges6(dst []IPRange, pos int, base uint64, low []uint32, full []layout.U128) {
	key := func(i int) layout.U128 {
		if low != nil {
			return layout.U128{Hi: base | uint64(low[i])<<16}
		}
		return full[i]
	}
	i := pos & 1
	if i != 0 {
		dst[0].to = layout.Addr6(sub128(key(0), layout.U128{Lo: 1}))
		dst = dst[1:]
	}
	var buf [rangesChunk][16]byte
	count := len(low) + len(full)
	for i+1 < count {
		n := min(rangesChunk, (count-i)&^1)
		if low != nil {
			keys := low[i : i+n]
			for k := 0; k < n; k += 2 {
				binary.BigEndian.PutUint64(buf[k][:8], base|uint64(keys[k])<<16)
				binary.BigEndian.PutUint64(buf[k][8:], 0)
				binary.BigEndian.PutUint64(buf[k+1][:8], (base|uint64(keys[k+1])<<16)-1)
				binary.BigEndian.PutUint64(buf[k+1][8:], math.MaxUint64)
			}
		} else {
			keys := full[i : i+n]
			for k := 0; k < n; k += 2 {
				from, to := keys[k], keys[k+1]
				if to.Lo == 0 {
					to.Hi--
				}
				to.Lo--
				binary.BigEndian.PutUint64(buf[k][:8], from.Hi)
				binary.BigEndian.PutUint64(buf[k][8:], from.Lo)
				binary.BigEndian.PutUint64(buf[k+1][:8], to.Hi)
				binary.BigEndian.PutUint64(buf[k+1][8:], to.Lo)
			}
		}
		for k := range n / 2 {
			dst[k].from = netip.AddrFrom16(buf[2*k])
			dst[k].to = netip.AddrFrom16(buf[2*k+1])
		}
		dst = dst[n/2:]
		i += n
	}
	if i < count {
		dst[0].from = layout.Addr6(key(i))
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
	return s.v4.Equal(&o.v4) && s.v6.Equal(&o.v6)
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
	// As in netipx, an empty receiver doesn't read b, which can be nil.
	if s.v4.Len() == 0 && s.v6.Len() == 0 {
		return false
	}
	return s == b || s.v4.Overlaps(&b.v4) || s.v6.Overlaps(&b.v6)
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
	var b4 []uint32
	var b6 []layout.U128
	if bitLen <= 32 {
		b4 = s.v4.Bounds()
		for i := 0; i < len(b4); i += 2 {
			from, to := span4At(b4, i)
			consider(from, to, true, 32)
		}
	}
	if bitLen <= 128 {
		b6 = s.v6.Bounds()
		for i := 0; i < len(b6); i += 2 {
			from, to := span6At(b6, i)
			consider(from, to, false, 128)
		}
	}
	if bestBits < 0 {
		return p, s, false
	}

	p = netip.PrefixFrom(keyPrefix(block, 0, blockIs4).Addr(), int(bitLen))
	return p, s.without(p, b4, b6), true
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

// Reuse the boundaries from the search so a bitmap expands only once.
func (s *IPSet) without(p netip.Prefix, b4 []uint32, b6 []layout.U128) *IPSet {
	if p.Addr().Is4() {
		from, to := prefixKeys4(p)
		cut := layout.FromSpans4([]layout.Span[uint32]{{From: from, To: to}})
		v4 := layout.Merge4(b4, cut, layout.Subtract)
		return &IPSet{v4: *layout.NewJump4(v4), v6: s.v6}
	}
	from, to := prefixKeys6(p)
	cut := layout.FromSpans6([]layout.Span[layout.U128]{{From: from, To: to}})
	v6 := layout.Merge6(b6, cut, layout.Subtract)
	return &IPSet{v4: s.v4, v6: *layout.NewJump6(v6)}
}

func newIPSet(v4 []uint32, v6 []layout.U128) *IPSet {
	return &IPSet{v4: *layout.NewJump4(v4), v6: *layout.NewJump6(v6)}
}
