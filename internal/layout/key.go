// Package layout holds the in-memory forms of an IP set and the searches
// on them.
package layout

import (
	"cmp"
	"encoding/binary"
	"math"
	"net/netip"
)

// U128 is an IPv6 address as an integer.
type U128 struct{ Hi, Lo uint64 }

// Compare returns -1, 0, or 1 if a is less than, equal to, or greater
// than b.
func (a U128) Compare(b U128) int {
	if c := cmp.Compare(a.Hi, b.Hi); c != 0 {
		return c
	}
	return cmp.Compare(a.Lo, b.Lo)
}

// Key4 returns ip as an integer. ip must be an IPv4 address. Key4 does not
// check that. The key of an IPv6 address has no meaning, and Key4 panics
// for the zero Addr.
//
// The key functions read the address with Addr.AsSlice. The compiler
// inlines AsSlice, and the bytes go to the stack and come back with loads
// of the same width. Addr.As16 returns an array, and the copy of that
// array reads 16 bytes that were written as two 8-byte stores. The CPU
// cannot forward such a read from its store buffer. In the benchmark that
// stall cost about 4 ns for each conversion, and it stopped the CPU from
// running lookups at the same time.
func Key4(ip netip.Addr) uint32 {
	return binary.BigEndian.Uint32(ip.AsSlice())
}

// Key6 returns ip as an integer. ip must be an IPv6 address, or Key6
// panics. Key6 ignores the zone.
func Key6(ip netip.Addr) U128 {
	b := ip.AsSlice()
	if len(b) != 16 {
		panic("layout: Key6 of an address that is not IPv6")
	}
	return U128{Hi: binary.BigEndian.Uint64(b), Lo: binary.BigEndian.Uint64(b[8:])}
}

// Key6NoZone returns ip as an integer. ok is false if ip is not an IPv6
// address or has a zone.
func Key6NoZone(ip netip.Addr) (k U128, ok bool) {
	b := ip.AsSlice()
	if len(b) != 16 || ip.Zone() != "" {
		return U128{}, false
	}
	return U128{Hi: binary.BigEndian.Uint64(b), Lo: binary.BigEndian.Uint64(b[8:])}, true
}

// Addr4 returns the IPv4 address for k.
func Addr4(k uint32) netip.Addr {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], k)
	return netip.AddrFrom4(b)
}

// Addr6 returns the IPv6 address for k.
func Addr6(k U128) netip.Addr {
	var b [16]byte
	binary.BigEndian.PutUint64(b[:8], k.Hi)
	binary.BigEndian.PutUint64(b[8:], k.Lo)
	return netip.AddrFrom16(b)
}

// keyOps holds the arithmetic that the generic code needs for a key type.
type keyOps[K any] struct {
	compare func(a, b K) int
	// next returns k+1. ok is false if k is the highest key.
	next func(k K) (n K, ok bool)
	// prev returns k-1. k must not be the lowest key.
	prev    func(k K) K
	highest K
}

var ops4 = keyOps[uint32]{
	compare: cmp.Compare[uint32],
	next:    func(k uint32) (uint32, bool) { return k + 1, k != math.MaxUint32 },
	prev:    func(k uint32) uint32 { return k - 1 },
	highest: math.MaxUint32,
}

var ops6 = keyOps[U128]{
	compare: U128.Compare,
	next: func(k U128) (U128, bool) {
		n := U128{Hi: k.Hi, Lo: k.Lo + 1}
		if n.Lo == 0 {
			n.Hi++
		}
		return n, n != U128{}
	},
	prev: func(k U128) U128 {
		p := U128{Hi: k.Hi, Lo: k.Lo - 1}
		if k.Lo == 0 {
			p.Hi--
		}
		return p
	},
	highest: U128{Hi: math.MaxUint64, Lo: math.MaxUint64},
}
