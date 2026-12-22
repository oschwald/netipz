// Package netipz is a replacement for go4.org/netipx with a fast IPSet.
//
// Every exported name of netipx is here with the same signature, so a
// change of the import path is the only change in most code. The package
// is a new implementation and needs only the standard library.
//
// The results are the same as those of netipx, with these exceptions:
//
//   - IPSet.ContainsRange reports false for a range that is not valid.
//     netipx can report true for a range with From after To.
//   - An error from IPSetBuilder.IPSet has no stack trace.
//   - The text of an error can differ.
//   - go vet rejects an IPSet as the argument of a %s verb, and it accepts
//     one of netipx. Print the result of Ranges instead.
//   - AddrPrior returns the zero Addr for every Addr that is not valid.
//     netipx returns an IPv6 address for one that is not the zero Addr,
//     such as the result of netip.Addr{}.Next().
//   - FromStdIPNet handles a mask that does not have the length of the
//     address. For an IPv4 address with a 16-byte mask, it subtracts 96
//     from the mask length, and ok is false if the length is below 96. For
//     an IPv6 address with a 4-byte mask, ok is false. netipx passes
//     the original length to netip.PrefixFrom, so an IPv4 address with a
//     mask of more than 32 ones gives ok and an invalid prefix.
//   - IPSet.RemoveFreePrefix skips IPv4 blocks for a length above 32, and
//     ok is false if no block fits. netipx can return ok with a prefix that
//     is not valid and a set that did not change.
//
// A value of this package is not a value of netipx. To pass an IPRange to
// code that takes a netipx.IPRange, make a new one from From and To.
package netipz

import (
	"encoding/binary"
	"errors"
	"math"
	"math/bits"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"github.com/oschwald/netipz/internal/layout"
)

// FromStdIP converts std to a netip.Addr. ok is false if std does not have
// 4 or 16 bytes.
//
// An IPv4 address in 16 bytes becomes an IPv4 address, not an IPv4-mapped
// IPv6 address. net.ParseIP returns IPv4 addresses in that form. Use
// netip.AddrFromSlice to keep the 16-byte form.
func FromStdIP(std net.IP) (ip netip.Addr, ok bool) {
	ip, ok = netip.AddrFromSlice(std)
	return ip.Unmap(), ok
}

// MustFromStdIP is FromStdIP, but it panics if std does not have 4 or 16
// bytes.
func MustFromStdIP(std net.IP) netip.Addr {
	ip, ok := FromStdIP(std)
	if !ok {
		panic("netipz: MustFromStdIP of a net.IP that does not have 4 or 16 bytes")
	}
	return ip
}

// FromStdIPRaw is FromStdIP, but an IPv4 address in 16 bytes stays an
// IPv4-mapped IPv6 address.
//
// Deprecated: use netip.AddrFromSlice.
func FromStdIPRaw(std net.IP) (ip netip.Addr, ok bool) {
	return netip.AddrFromSlice(std)
}

// ParsePrefixOrAddr parses s, which is an address such as "192.0.2.1" or
// "2001:db8::68", or a prefix such as "192.0.2.1/24". For a prefix it
// returns the address part with no bits masked.
func ParsePrefixOrAddr(s string) (netip.Addr, error) {
	if strings.IndexByte(s, '/') < 0 {
		return netip.ParseAddr(s)
	}
	p, err := netip.ParsePrefix(s)
	return p.Addr(), err
}

// AddrNext returns the address after ip. It returns the zero Addr if ip is
// the highest address of its family.
//
// For an Addr that is not valid, the result is the one of netipx, which
// counts in the 16 bytes of the Addr: ::1 for the zero Addr.
// netip.Addr.Next returns an Addr that is not valid there. That Addr is
// not always the zero Addr, so check it with IsValid.
//
// Deprecated: use netip.Addr.Next.
func AddrNext(ip netip.Addr) netip.Addr {
	if !ip.IsValid() {
		return nextOfInvalid(ip)
	}
	return ip.Next()
}

// AddrPrior returns the address before ip. It returns the zero Addr if ip
// is the lowest address of its family.
//
// It returns the zero Addr for every Addr that is not valid.
//
// Deprecated: use netip.Addr.Prev.
func AddrPrior(ip netip.Addr) netip.Addr {
	// The answer of netipx for the result of netip.Addr{}.Next() needs a
	// function call here. The call made every AddrPrior 0.2 ns slower.
	if !ip.IsValid() {
		return netip.Addr{}
	}
	return ip.Prev()
}

// FromStdAddr makes a netip.AddrPort from the fields of a net.TCPAddr or a
// net.UDPAddr. ok is false if stdIP does not have 4 or 16 bytes, if port
// is not in the range 0 to 65535, or if an IPv4 address has a zone.
func FromStdAddr(stdIP net.IP, port int, zone string) (ap netip.AddrPort, ok bool) {
	ip, ok := FromStdIP(stdIP)
	if !ok || port < 0 || port > math.MaxUint16 {
		return netip.AddrPort{}, false
	}
	if zone == "" {
		return netip.AddrPortFrom(ip, uint16(port)), true
	}
	if ip.Is4() {
		return netip.AddrPort{}, false
	}
	return netip.AddrPortFrom(ip.WithZone(zone), uint16(port)), true
}

// FromStdIPNet converts std to a netip.Prefix. ok is false if the address
// does not have 4 or 16 bytes, or if the mask does not have 4 or 16 bytes,
// or if the ones of the mask are not all at the start.
//
// For an IPv4 address, of 4 or of 16 bytes, a 16-byte mask counts from the
// start of the IPv4-mapped IPv6 address: 104 ones give a /8. ok is false if
// such a mask has fewer than 96 ones. ok is also false for an IPv6 address
// with a 4-byte mask. netipx passes the original length to
// netip.PrefixFrom, so an IPv4 address with a mask of more than 32 ones
// gives ok and an invalid prefix there.
func FromStdIPNet(std *net.IPNet) (prefix netip.Prefix, ok bool) {
	ip, ok := FromStdIP(std.IP)
	if !ok {
		return netip.Prefix{}, false
	}
	// host is the mask with each bit flipped, so its ones are the host
	// bits. Integer math takes less time than the loop in IPMask.Size.
	if len(std.Mask) == net.IPv4len && ip.Is4() {
		host := ^binary.BigEndian.Uint32(std.Mask)
		if host&(host+1) != 0 {
			return netip.Prefix{}, false
		}
		return netip.PrefixFrom(ip, bits.LeadingZeros32(host)), true
	}
	if len(std.Mask) != net.IPv6len {
		return netip.Prefix{}, false
	}
	host := layout.U128{
		Hi: ^binary.BigEndian.Uint64(std.Mask),
		Lo: ^binary.BigEndian.Uint64(std.Mask[8:]),
	}
	// For an IPv4 address, more than 32 host bits means that the first 96
	// bits of the mask are not all ones.
	hostBits := len128(host)
	if hostBits > ip.BitLen() || host != lowBits(hostBits) {
		return netip.Prefix{}, false
	}
	return netip.PrefixFrom(ip, ip.BitLen()-hostBits), true
}

// RangeOfPrefix returns the range from the first to the last address of p.
// It returns the zero IPRange if p is not valid.
func RangeOfPrefix(p netip.Prefix) IPRange {
	p = p.Masked()
	if !p.IsValid() {
		return IPRange{}
	}
	return IPRange{from: p.Addr(), to: PrefixLastIP(p)}
}

// PrefixIPNet converts p to a net.IPNet. The result is never nil. It is an
// empty net.IPNet if p is not valid.
func PrefixIPNet(p netip.Prefix) *net.IPNet {
	n := new(net.IPNet)
	if p.IsValid() {
		n.IP = p.Addr().AsSlice()
		n.Mask = net.CIDRMask(p.Bits(), p.Addr().BitLen())
	}
	return n
}

// AddrIPNet returns a net.IPNet that holds only addr: the mask has all
// bits set. The result is never nil, and it does not have the zone of
// addr. It is an empty net.IPNet if addr is not valid.
func AddrIPNet(addr netip.Addr) *net.IPNet {
	n := new(net.IPNet)
	if addr.IsValid() {
		n.IP = addr.AsSlice()
		n.Mask = net.CIDRMask(addr.BitLen(), addr.BitLen())
	}
	return n
}

// PrefixLastIP returns the highest address of p. It returns the zero Addr
// if p is not valid.
func PrefixLastIP(p netip.Prefix) netip.Addr {
	if !p.IsValid() {
		return netip.Addr{}
	}
	ip, hostBits := p.Addr(), p.Addr().BitLen()-p.Bits()
	if ip.Is4() {
		return layout.Addr4(layout.Key4(ip) | uint32(lowBits(hostBits).Lo))
	}
	k := layout.Key6(ip)
	host := lowBits(hostBits)
	return layout.Addr6(layout.U128{Hi: k.Hi | host.Hi, Lo: k.Lo | host.Lo})
}

// IPRange is a range of IP addresses. The range includes both ends.
//
// A valid range has 2 valid addresses of the same family, and From is not
// after To. An IPv4-mapped IPv6 address is an IPv6 address here. A range
// holds no zones. The zero IPRange is not valid.
type IPRange struct {
	from, to netip.Addr
}

// IPRangeFrom returns the range that starts at from and ends at to. It
// drops the zones of the addresses and does not check that the range is
// valid.
func IPRangeFrom(from, to netip.Addr) IPRange {
	return IPRange{from: from.WithZone(""), to: to.WithZone("")}
}

// ParseIPRange parses a range of the form "192.0.2.1-192.0.2.9": 2
// addresses with a hyphen between them. It returns an error if an address
// does not parse or if the range is not valid.
func ParseIPRange(s string) (IPRange, error) {
	first, last, found := strings.Cut(s, "-")
	if !found {
		return IPRange{}, errors.New("netipz: no hyphen: " + strconv.Quote(s))
	}
	from, err := netip.ParseAddr(first)
	if err != nil {
		return IPRange{}, errors.New(
			"netipz: first address of " + strconv.Quote(s) + ": " + err.Error(),
		)
	}
	to, err := netip.ParseAddr(last)
	if err != nil {
		// netipx returns the first address with this error, and callers
		// can depend on it.
		r := IPRange{from: from.WithZone("")}
		return r, errors.New("netipz: last address of " + strconv.Quote(s) + ": " + err.Error())
	}
	r := IPRange{from: from.WithZone(""), to: to.WithZone("")}
	if !r.IsValid() {
		return r, errors.New("netipz: " + strconv.Quote(s) +
			" is not a range: the families differ or the first address is after the last")
	}
	return r, nil
}

// MustParseIPRange is ParseIPRange, but it panics on an error. Use it for
// constants and tests.
func MustParseIPRange(s string) IPRange {
	r, err := ParseIPRange(s)
	if err != nil {
		panic(err)
	}
	return r
}

// From returns the lowest address of r.
func (r IPRange) From() netip.Addr { return r.from }

// To returns the highest address of r.
func (r IPRange) To() netip.Addr { return r.to }

// maxRangeText is the length of the longest text form of a range with no
// zone. A longer text makes append allocate.
const maxRangeText = len(
	"ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff-ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff",
)

// String returns r in the form that ParseIPRange takes. It returns
// "zero IPRange" if an address of r is not valid, and "invalid IPRange" if
// r is not valid for another reason.
func (r IPRange) String() string {
	switch {
	case r.IsValid():
		// The text goes to the stack first, so the result is one
		// allocation and not three.
		var buf [maxRangeText]byte
		return string(r.AppendTo(buf[:0]))
	case !r.from.IsValid() || !r.to.IsValid():
		return "zero IPRange"
	}
	return "invalid IPRange"
}

// AppendTo appends the text form of r to b and returns the longer slice.
// It appends nothing for the zero IPRange.
func (r IPRange) AppendTo(b []byte) []byte {
	if r.IsZero() {
		return b
	}
	b = r.from.AppendTo(b)
	b = append(b, '-')
	return r.to.AppendTo(b)
}

// MarshalText implements encoding.TextMarshaler. The text is the form that
// ParseIPRange takes, and it is empty for the zero IPRange. ParseIPRange
// does not take the text of a range that is not valid and not zero.
//
//nolint:unparam // encoding.TextMarshaler has the error result.
func (r IPRange) MarshalText() ([]byte, error) {
	// The text goes to the stack first, so the result is one allocation
	// of the right size.
	var buf [maxRangeText]byte
	return append([]byte{}, r.AppendTo(buf[:0])...), nil
}

// UnmarshalText implements encoding.TextUnmarshaler. It takes the text
// that MarshalText makes for a valid range or the zero IPRange. It returns
// an error if r is not the zero IPRange before the call. After an error
// from the text, r can hold a range that is not valid, so set r to the
// zero IPRange before the next call.
func (r *IPRange) UnmarshalText(text []byte) error {
	if !r.IsZero() {
		return errors.New("netipz: UnmarshalText needs a zero IPRange")
	}
	if len(text) == 0 {
		return nil
	}
	var err error
	*r, err = ParseIPRange(string(text))
	return err
}

// IsZero reports whether r is the zero IPRange.
func (r IPRange) IsZero() bool { return r == IPRange{} }

// IsValid reports whether both addresses of r are valid and of the same
// family, and From is not after To.
func (r IPRange) IsValid() bool {
	return r.from.IsValid() && r.from.BitLen() == r.to.BitLen() && r.from.Compare(r.to) <= 0
}

// Valid reports whether r is valid.
//
// Deprecated: use IsValid.
func (r IPRange) Valid() bool { return r.IsValid() }

// Contains reports whether addr is in r. It reports false if r is not
// valid or addr has a zone.
func (r IPRange) Contains(addr netip.Addr) bool {
	return r.IsValid() && addr.Zone() == "" && r.from.Compare(addr) <= 0 && addr.Compare(r.to) <= 0
}

// Overlaps reports whether r and o share an address. It reports false if
// one of them is not valid.
func (r IPRange) Overlaps(o IPRange) bool {
	return r.IsValid() && o.IsValid() && r.from.Compare(o.to) <= 0 && o.from.Compare(r.to) <= 0
}

// Prefixes returns the shortest list of prefixes that covers exactly r, in
// address order. It returns nil if r is not valid.
func (r IPRange) Prefixes() []netip.Prefix {
	return r.AppendPrefixes(nil)
}

// AppendPrefixes appends the prefixes of r to dst. It returns nil, not
// dst, if r is not valid.
func (r IPRange) AppendPrefixes(dst []netip.Prefix) []netip.Prefix {
	if !r.IsValid() {
		return nil
	}
	from, to := r.keys()
	return appendPrefixes(dst, from, to, r.from.Is4())
}

// Prefix returns r as one prefix. ok is false if r is not valid or is not
// exactly one prefix.
func (r IPRange) Prefix() (p netip.Prefix, ok bool) {
	if !r.IsValid() {
		return netip.Prefix{}, false
	}
	from, to := r.keys()
	// The bits from the first bit that differs to the end are the host
	// bits. They must be all zeros in From and all ones in To.
	hostBits := len128(layout.U128{Hi: from.Hi ^ to.Hi, Lo: from.Lo ^ to.Lo})
	host := lowBits(hostBits)
	if from.Hi&host.Hi != 0 || from.Lo&host.Lo != 0 || to.Hi&host.Hi != host.Hi ||
		to.Lo&host.Lo != host.Lo {
		return netip.Prefix{}, false
	}
	return keyPrefix(from, hostBits, r.from.Is4()), true
}

// ComparePrefix orders prefixes by the length of the address, then by the
// length of the prefix, then by the address. It returns -1, 0 or 1.
func ComparePrefix(a, b netip.Prefix) int {
	d := a.Addr().BitLen() - b.Addr().BitLen()
	if d == 0 {
		d = a.Bits() - b.Bits()
	}
	switch {
	case d < 0:
		return -1
	case d > 0:
		return 1
	}
	return a.Addr().Compare(b.Addr())
}

// nextOfInvalid returns what netipx gives for the address after an Addr
// that is not valid: it counts in the 16 bytes of the Addr. The code is
// not in AddrNext, where it made the call for a valid Addr slower.
func nextOfInvalid(ip netip.Addr) netip.Addr {
	return netip.AddrFrom16(ip.As16()).Next()
}

// keys returns the ends of r as integers. r must be valid. An IPv4 address
// is in the low 32 bits.
func (r IPRange) keys() (from, to layout.U128) {
	if r.from.Is4() {
		return layout.U128{
			Lo: uint64(layout.Key4(r.from)),
		}, layout.U128{
			Lo: uint64(layout.Key4(r.to)),
		}
	}
	return layout.Key6(r.from), layout.Key6(r.to)
}

// appendPrefixes appends the prefixes that cover exactly the keys from next
// to end. is4 says that the keys are IPv4 addresses in the low 32 bits.
func appendPrefixes(dst []netip.Prefix, next, end layout.U128, is4 bool) []netip.Prefix {
	for {
		hostBits := blockBits(next, end)
		dst = append(dst, keyPrefix(next, hostBits, is4))
		last := or128(next, lowBits(hostBits))
		if last == end {
			return dst
		}
		next = add128(last, layout.U128{Lo: 1})
	}
}

// blockBits returns the count of host bits of the largest prefix that
// starts at next and holds no key above end.
func blockBits(next, end layout.U128) int {
	// The zero bits at the end of next limit the size, because a prefix
	// starts at a multiple of its size. The keys that are left limit it
	// too.
	left := sub128(end, next)
	sizeBits := 128
	if left != lowBits(128) {
		sizeBits = len128(add128(left, layout.U128{Lo: 1})) - 1
	}
	return min(sizeBits, trailingZeros128(next))
}

// keyPrefix returns the prefix that starts at the key k and has hostBits
// bits that are not in the prefix.
func keyPrefix(k layout.U128, hostBits int, is4 bool) netip.Prefix {
	if is4 {
		return netip.PrefixFrom(layout.Addr4(uint32(k.Lo)), 32-hostBits)
	}
	return netip.PrefixFrom(layout.Addr6(k), 128-hostBits)
}

// lowBits returns the integer with the n lowest bits set. n is 0 to 128.
func lowBits(n int) layout.U128 {
	switch {
	case n >= 128:
		return layout.U128{Hi: math.MaxUint64, Lo: math.MaxUint64}
	case n >= 64:
		return layout.U128{Hi: 1<<(n-64) - 1, Lo: math.MaxUint64}
	}
	return layout.U128{Lo: 1<<n - 1}
}

func sub128(a, b layout.U128) layout.U128 {
	lo, borrow := bits.Sub64(a.Lo, b.Lo, 0)
	hi, _ := bits.Sub64(a.Hi, b.Hi, borrow)
	return layout.U128{Hi: hi, Lo: lo}
}

func add128(a, b layout.U128) layout.U128 {
	lo, carry := bits.Add64(a.Lo, b.Lo, 0)
	hi, _ := bits.Add64(a.Hi, b.Hi, carry)
	return layout.U128{Hi: hi, Lo: lo}
}

// len128 returns the count of bits that a needs: 0 for 0, 128 if the top
// bit is set.
func len128(a layout.U128) int {
	if a.Hi != 0 {
		return 64 + bits.Len64(a.Hi)
	}
	return bits.Len64(a.Lo)
}

// trailingZeros128 returns the count of zero bits at the low end of a: 128
// for 0.
func trailingZeros128(a layout.U128) int {
	if a.Lo != 0 {
		return bits.TrailingZeros64(a.Lo)
	}
	return 64 + bits.TrailingZeros64(a.Hi)
}

func or128(a, b layout.U128) layout.U128 {
	return layout.U128{Hi: a.Hi | b.Hi, Lo: a.Lo | b.Lo}
}
