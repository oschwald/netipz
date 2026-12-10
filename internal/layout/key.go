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

// Key4 returns ip as an integer. ip must be an IPv4 address.
func Key4(ip netip.Addr) uint32 {
	b := ip.As4()
	return binary.BigEndian.Uint32(b[:])
}

// Key6 returns ip as an integer. ip must be an IPv6 address, or Key6
// panics. Key6 ignores the zone.
func Key6(ip netip.Addr) U128 {
	k, n := key6(ip)
	if n < 16 {
		panic("layout: Key6 of an address that is not IPv6")
	}
	return k
}

// Key6NoZone returns ip as an integer. ok is false if ip is not an IPv6
// address or has a zone.
func Key6NoZone(ip netip.Addr) (k U128, ok bool) {
	k, n := key6(ip)
	return k, n == 16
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

// SpanChunk is the most boundaries that SpanAddrs6 converts in one call.
const SpanChunk = 64

// SpanAddrs6 writes the first and the last address of each range in b to
// dst. b is a part of a boundary array with an even length of at most
// SpanChunk, so each range has both of its boundaries.
//
// SpanAddrs6 writes the bytes of all keys first and makes the addresses
// from them after that. Addr6 does both steps for one key at a time. The
// CPU then reads 16 bytes that it wrote as two 8-byte stores a moment
// before, and it cannot forward that read from its store buffer. In the
// benchmark a read-out of a set with Addr6 took twice as long.
func SpanAddrs6(dst *[SpanChunk]netip.Addr, b []U128) {
	var buf [SpanChunk][16]byte
	for i := 0; i+1 < len(b); i += 2 {
		from, last := b[i], b[i+1]
		if last.Lo == 0 {
			last.Hi--
		}
		last.Lo--
		binary.BigEndian.PutUint64(buf[i][:8], from.Hi)
		binary.BigEndian.PutUint64(buf[i][8:], from.Lo)
		binary.BigEndian.PutUint64(buf[i+1][:8], last.Hi)
		binary.BigEndian.PutUint64(buf[i+1][8:], last.Lo)
	}
	for i := range len(b) {
		dst[i] = netip.AddrFrom16(buf[i])
	}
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

// maxStackZone is the longest zone that key6 reads with no allocation. A
// zone is the name of a network interface on most systems, and Linux
// limits that name to 15 bytes.
const maxStackZone = 16

// key6 returns the first 16 bytes of the binary form of ip as an integer,
// and the length of the binary form. The length is 16 for an IPv6 address
// with no zone. The key is zero if the length is below 16.
//
// key6 does not use Addr.As16. As16 returns a 16-byte array, and the copy
// of that array reads 16 bytes that were written as two 8-byte stores. The
// CPU cannot forward such a read from its store buffer. In the benchmark
// that stall cost about 4 ns for each conversion, and it stopped the CPU
// from running lookups at the same time.
func key6(ip netip.Addr) (k U128, n int) {
	// The room after the first 16 bytes is for a zone. AppendBinary
	// allocates if the zone is longer than that.
	var buf [16 + maxStackZone]byte
	b, err := ip.AppendBinary(buf[:0])
	if err != nil {
		// AppendBinary has no error path in Go 1.26.
		panic(err)
	}
	if len(b) < 16 {
		return U128{}, len(b)
	}
	return U128{
		Hi: binary.BigEndian.Uint64(b),
		Lo: binary.BigEndian.Uint64(b[8:]),
	}, len(b)
}
