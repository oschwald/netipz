// Package gen makes the inputs and the queries for the benchmarks. Every
// result is a function of its arguments only.
package gen

import (
	"math/bits"
	"math/rand/v2"
	"net/netip"
	"slices"

	"go4.org/netipx"

	"github.com/oschwald/netipz/internal/layout"
)

// Family selects the address families in an input.
type Family uint8

// The address families.
const (
	V4 Family = iota
	V6
	Mixed
)

func (f Family) String() string { return [...]string{"V4", "V6", "Mixed"}[f] }

// Shape selects how the ranges of an input are placed and sized.
type Shape uint8

// The shapes.
const (
	// Singles is single addresses spread at random, as in a blocklist.
	Singles Shape = iota
	// BGP is aligned prefixes with lengths like a routing table.
	BGP
	// Unaligned is ranges with no prefix alignment, as in a GeoIP CSV.
	Unaligned
	// Clustered puts 90% of the ranges inside 4 small blocks.
	Clustered
	// Huge is a short fixed list of reserved networks. It ignores n.
	Huge
)

func (s Shape) String() string {
	return [...]string{"Singles", "BGP", "Unaligned", "Clustered", "Huge"}[s]
}

// Mix selects how query addresses are drawn.
type Mix uint8

// The query mixes.
const (
	// Uniform draws each hit from a random range.
	Uniform Mix = iota
	// Skewed draws 90% of the hits from 1% of the ranges.
	Skewed
	// Sorted is Uniform in ascending order.
	Sorted
)

func (m Mix) String() string { return [...]string{"Uniform", "Skewed", "Sorted"}[m] }

// Ranges returns about n ranges in random order. Most ranges do not touch
// another range, so a set built from them holds about n ranges.
func Ranges(shape Shape, fam Family, n int, seed uint64) []netipx.IPRange {
	rng := rand.New(rand.NewPCG(seed, uint64(shape)<<8|uint64(fam)))
	var out []netipx.IPRange
	switch fam {
	case V4:
		out = ranges4(rng, shape, n)
	case V6:
		out = ranges6(rng, shape, n)
	default:
		out = append(ranges4(rng, shape, n/2), ranges6(rng, shape, n-n/2)...)
	}
	rng.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// queryStream keeps the random numbers of Queries apart from those of
// Ranges for the same seed. With one stream for both, a random query for a
// set of single addresses was always an address of the set.
const queryStream = 1 << 32

// maxMissDraws is the most addresses that Queries draws for one miss. A
// set that holds almost every address would not let the function return.
const maxMissDraws = 1 << 20

// Queries returns n addresses in the families of fam. hitRate is the
// fraction that is inside set. Half of the misses are just past the end of a
// range. The other half are random addresses.
func Queries(
	set []netipx.IPRange,
	fam Family,
	mix Mix,
	hitRate float64,
	n int,
	seed uint64,
) []netip.Addr {
	rng := rand.New(rand.NewPCG(seed, queryStream|uint64(mix)))

	var b netipx.IPSetBuilder
	for _, r := range set {
		b.AddRange(r)
	}
	built, err := b.IPSet()
	if err != nil {
		panic(err)
	}

	if len(set) == 0 {
		panic("gen: Queries needs a set with at least one range")
	}
	hot := max(1, len(set)/100)
	stride := len(set) / hot
	out := make([]netip.Addr, 0, n)
	for len(out) < n {
		if rng.Float64() < hitRate {
			r := set[rng.IntN(len(set))]
			if mix == Skewed && rng.IntN(10) < 9 {
				r = set[rng.IntN(hot)*stride]
			}
			out = append(out, addrIn(rng, r))
			continue
		}
		// Draw until the address is a miss. A new draw of hit or miss here
		// would raise the hit rate. The kind of miss stays the same too,
		// or the kind that fails more often would get less than half.
		near := rng.IntN(2) == 0
		for draws := 0; ; draws++ {
			if draws == maxMissDraws {
				panic("gen: Queries found no address outside the set")
			}
			// A set can have no miss of one kind, so try the other.
			if draws == maxMissDraws/2 {
				near = !near
			}
			ip := randomAddr(rng, fam)
			if near {
				ip = addrAfter(rng, set[rng.IntN(len(set))])
			}
			if ip.IsValid() && !built.Contains(ip) {
				out = append(out, ip)
				break
			}
		}
	}
	if mix == Sorted {
		slices.SortFunc(out, netip.Addr.Compare)
	}
	return out
}

// RandomAddrs fills out with random addresses in the families of fam. An
// IPv4 address is random over the whole space. An IPv6 address is random
// in 2000::/3, because a set of real networks has nothing outside it and a
// lookup there ends at once.
func RandomAddrs(rng *rand.Rand, fam Family, out []netip.Addr) {
	for i := range out {
		out[i] = randomAddr(rng, fam)
	}
}

func ranges4(rng *rand.Rand, shape Shape, n int) []netipx.IPRange {
	if shape == Huge {
		return prefixRanges(
			"10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16",
			"172.16.0.0/12", "192.168.0.0/16", "224.0.0.0/4", "240.0.0.0/4",
		)
	}

	// BGP starts are on a /24 grid, which has 2^24 places. Above 1M ranges
	// that grid is too full to hold n ranges that do not join, so the
	// starts go on a /28 grid.
	grid := uint32(0xFF)
	if n > 1<<20 {
		grid = 0xF
	}

	blocks := clusterBlocks4(n)
	starts := make([]uint32, n)
	for i := range starts {
		starts[i] = rng.Uint32()
		switch {
		case shape == BGP:
			starts[i] &^= grid
		case shape == Clustered && rng.IntN(10) < 9:
			block := blocks[rng.IntN(len(blocks))]
			size := uint32(1) << (32 - block.Bits())
			starts[i] = layout.Key4(block.Addr()) + rng.Uint32N(size)
		default:
			// The start stays random over the whole space.
		}
	}
	slices.Sort(starts)
	starts = slices.Compact(starts)

	out := make([]netipx.IPRange, 0, len(starts))
	for i, start := range starts {
		room := uint64(1)<<32 - uint64(start)
		if i+1 < len(starts) {
			room = uint64(starts[i+1] - start)
		}
		var size uint64
		if shape == BGP {
			size = min(uint64(1)<<(32-prefixLen4(rng)), room)
			if start != 0 {
				size = min(size, uint64(1)<<bits.TrailingZeros32(start))
			}
			size = 1 << (bits.Len64(size) - 1)
		} else {
			// Leave one address free so that the next range does not join
			// this range.
			size = min(rangeSize(rng, shape), max(room-1, 1))
		}
		out = append(
			out,
			netipx.IPRangeFrom(layout.Addr4(start), layout.Addr4(start+uint32(size-1))),
		)
	}
	return out
}

func ranges6(rng *rand.Rand, shape Shape, n int) []netipx.IPRange {
	if shape == Huge {
		return prefixRanges(
			"::1/128", "64:ff9b::/96", "2001:db8::/32", "fc00::/7", "fe80::/10", "ff00::/8",
		)
	}

	blocks := [...]uint64{
		0x2001_0db8_0001_0000, 0x2400_cb00_0002_0000, 0x2a03_2880_0003_0000, 0x2c0f_f248_0004_0000,
	}
	out := make([]netipx.IPRange, 0, n)
	for range n {
		hi := globalUnicastHi(rng)
		if shape == BGP {
			l := prefixLen6(rng)
			host := uint64(1)<<(64-l) - 1
			hi &^= host
			out = append(out, netipx.IPRangeFrom(
				layout.Addr6(layout.U128{Hi: hi}),
				layout.Addr6(layout.U128{Hi: hi | host, Lo: ^uint64(0)}),
			))
			continue
		}
		if shape == Clustered && rng.IntN(10) < 9 {
			hi = blocks[rng.IntN(len(blocks))] | rng.Uint64N(1<<16)
		}
		lo := rng.Uint64() >> 1
		out = append(out, netipx.IPRangeFrom(
			layout.Addr6(layout.U128{Hi: hi, Lo: lo}),
			layout.Addr6(layout.U128{Hi: hi, Lo: lo + rangeSize(rng, shape) - 1}),
		))
	}
	return out
}

// addrIn returns a random address in r.
func addrIn(rng *rand.Rand, r netipx.IPRange) netip.Addr {
	if r.From().Is4() {
		from, to := layout.Key4(r.From()), layout.Key4(r.To())
		return layout.Addr4(from + uint32(rng.Uint64N(uint64(to-from)+1)))
	}
	from, to := layout.Key6(r.From()), layout.Key6(r.To())
	// The span is the size of r, or 2^32 if r is larger.
	span := uint64(1) << 32
	lo, borrow := bits.Sub64(to.Lo, from.Lo, 0)
	if to.Hi-from.Hi-borrow == 0 && lo < span {
		span = lo + 1
	}
	return layout.Addr6(add6(from, rng.Uint64N(span)))
}

func randomAddr(rng *rand.Rand, fam Family) netip.Addr {
	if fam == V4 || fam == Mixed && rng.IntN(2) == 0 {
		return layout.Addr4(rng.Uint32())
	}
	return layout.Addr6(layout.U128{Hi: globalUnicastHi(rng), Lo: rng.Uint64()})
}

// addrAfter returns an address 1 to 4 addresses past the end of r. It
// returns the zero Addr if that address does not exist.
func addrAfter(rng *rand.Rand, r netipx.IPRange) netip.Addr {
	d := 1 + rng.Uint64N(4)
	if r.To().Is4() {
		to := uint64(layout.Key4(r.To())) + d
		if to > 0xFFFF_FFFF {
			return netip.Addr{}
		}
		return layout.Addr4(uint32(to))
	}
	to := layout.Key6(r.To())
	after := add6(to, d)
	if after.Compare(to) < 0 {
		return netip.Addr{}
	}
	return layout.Addr6(after)
}

// clusterBlocks4 returns the 4 blocks that hold 90% of the Clustered IPv4
// ranges. Each block has room for about 4n addresses, so the ranges in a
// block are a few addresses apart.
func clusterBlocks4(n int) []netip.Prefix {
	blockBits := 32 - min(max(bits.Len(uint(4*n)), 12), 24)
	out := make([]netip.Prefix, 0, 4)
	for _, base := range [...]uint32{0x0A00_0000, 0x3E00_0000, 0x8C00_0000, 0xC800_0000} {
		out = append(out, netip.PrefixFrom(layout.Addr4(base), blockBits))
	}
	return out
}

func prefixLen4(rng *rand.Rand) int {
	switch p := rng.IntN(100); {
	case p < 60:
		return 24
	case p < 90:
		return 16 + rng.IntN(8)
	default:
		return 8 + rng.IntN(8)
	}
}

func prefixLen6(rng *rand.Rand) int {
	switch p := rng.IntN(100); {
	case p < 50:
		return 48
	case p < 80:
		return 32
	default:
		return 29 + rng.IntN(19)
	}
}

// rangeSize returns the count of addresses in a range that is not a prefix.
func rangeSize(rng *rand.Rand, shape Shape) uint64 {
	switch shape {
	case Unaligned:
		// Log-uniform from 1 to 65,536.
		return 1 + rng.Uint64N(1<<rng.IntN(17))
	case Clustered:
		return 1 + rng.Uint64N(8)
	default:
		return 1
	}
}

// globalUnicastHi returns the top 64 bits of a random address in 2000::/3.
func globalUnicastHi(rng *rand.Rand) uint64 {
	return 0x2000_0000_0000_0000 | rng.Uint64()>>3
}

func add6(k layout.U128, d uint64) layout.U128 {
	lo, carry := bits.Add64(k.Lo, d, 0)
	return layout.U128{Hi: k.Hi + carry, Lo: lo}
}

func prefixRanges(prefixes ...string) []netipx.IPRange {
	out := make([]netipx.IPRange, 0, len(prefixes))
	for _, p := range prefixes {
		out = append(out, netipx.RangeOfPrefix(netip.MustParsePrefix(p)))
	}
	return out
}
