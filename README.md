# netipz

A replacement for [netipx](https://pkg.go.dev/go4.org/netipx) with a fast
`IPSet`.

`netipx.IPSet` does a binary search over a slice of ranges for each
lookup. That gets slow when a set holds many networks. This package has
the whole API of netipx, and `Contains` is 6 to 24 times faster on large
sets. It needs only the standard library.

```sh
go get github.com/oschwald/netipz
```

## Usage

Every exported name of netipx is here with the same signature: `IPSet`,
`IPSetBuilder`, `IPRange` and the helper functions. In most code the
import path is the only change. The package needs Go 1.26 or later.

Build a set and query it:

```go
var b netipz.IPSetBuilder
b.AddPrefix(netip.MustParsePrefix("10.0.0.0/8"))
b.RemovePrefix(netip.MustParsePrefix("10.1.0.0/16"))
b.AddRange(netipz.MustParseIPRange("2001:db8::1-2001:db8::ff"))
set, err := b.IPSet()
if err != nil {
	return err
}

set.Contains(netip.MustParseAddr("10.2.3.4"))              // true
set.Contains(netip.MustParseAddr("10.1.2.3"))              // false
set.ContainsPrefix(netip.MustParsePrefix("10.200.0.0/16")) // true
```

Combine sets with a builder, and read a set back as ranges or prefixes:

```go
var b netipz.IPSetBuilder
b.AddSet(office)
b.Intersect(blocked)
both, err := b.IPSet()
if err != nil {
	return err
}

both.Ranges()   // [10.9.0.0-10.9.255.255]
both.Prefixes() // [10.9.0.0/16]
```

A set is immutable and safe for use from many goroutines. A builder is
not.

A `netipz.IPRange` is not a `netipx.IPRange`. To pass a range to code
that still uses netipx, make a new one from `From` and `To`.

## Performance

`Contains`, in ns per lookup, with a new random address on each lookup.
The sets hold prefixes with lengths like a routing table.

| Set                      | netipx | netipz |
| ------------------------ | -----: | -----: |
| IPv4, 100,000 prefixes   |    112 |    4.7 |
| IPv4, 1,000,000 prefixes |    237 |    9.9 |
| IPv6, 100,000 prefixes   |    109 |    9.6 |
| IPv6, 1,000,000 prefixes |    245 |     38 |

Where this package is faster or smaller:

- `Contains` is faster at every set size that was measured, from 1 range
  (4 times) to 1,000,000.
- `ContainsRange`, `ContainsPrefix`, `OverlapsRange` and `OverlapsPrefix`
  each cost about one lookup. netipx scans every range, which takes
  milliseconds on a set of 1,000,000.
- Union, intersection and subtraction of sets of 1,000,000 ranges are 7
  to 18 times faster. A build is 2 to 2.7 times faster.
- A set uses about 13 bytes per IPv4 range and 36 bytes per IPv6 range.
  netipx uses 48 bytes for both.

Where it is not:

- `Ranges` is up to 15% slower than netipx for IPv4 sets of 1,000 ranges
  or fewer, and 30% to 45% slower for IPv6 sets of that size. The set
  stores integers and must make each address. At 1,000,000 ranges it is
  faster than netipx.
- `ParseIPRange` is 2% to 3% slower.
- A set has a fixed cost of 176 bytes, against 24 for netipx. A set of
  fewer than about 6 IPv4 ranges or 12 IPv6 ranges uses more memory.
- Most helper functions, such as the conversions from `net.IP`, take the
  same time as in netipx. Both packages call the same standard library
  functions.

All numbers are from one x86-64 desktop CPU. No ARM CPU was measured.
[bench/RESULTS.md](bench/RESULTS.md) has the full numbers and says how
they were measured. It covers other input shapes, set sizes and query
mixes, and it compares the package with
[bart](https://github.com/gaissmai/bart).

To run the benchmarks:

```sh
cd bench
go test -run '^$' -bench Contains
```

## Differences from netipx

- `ContainsRange` reports false for a range that is not valid. netipx can
  report true for a range with `From` after `To`.
- An error from `IPSetBuilder.IPSet` has no stack trace.
- The text of an error can differ.
- `go vet` rejects an `IPSet` as the argument of a `%s` verb, and it
  accepts one of netipx. Print `set.Ranges()` instead.
- `AddrPrior` returns the zero `Addr` for every `Addr` that is not valid.
  netipx returns an IPv6 address for one that is not the zero `Addr`, such
  as the result of `netip.Addr{}.Next()`.
- `FromStdIPNet` handles a mask that does not have the length of the
  address. For an IPv4 address with a 16-byte mask, it subtracts 96 from
  the mask length, and `ok` is false if the length is below 96. For an IPv6
  address with a 4-byte mask, `ok` is false. netipx passes the
  original length to `netip.PrefixFrom`, so an IPv4 address with a mask of
  more than 32 ones gives `ok` true and an invalid prefix.
- `RemoveFreePrefix` skips IPv4 blocks for a length above 32, and `ok` is
  false if no block fits. netipx can return `ok` true with a prefix that is
  not valid and a set that did not change.

All other results are the same. The module in `conformance/` runs the
`IPSet` tests of netipx. It also calls every function with the same input
in both packages, and a fuzz test compares every set operation:

```sh
cd conformance
go test -fuzz=FuzzAgainstNetipx -fuzztime=1m -fuzzminimizetime=1s .
```

netipx has years of use in production. This package is new, and these
tests are the evidence that it gives the same results.

## Background

The project started as a search for a faster `IPSet`. It compared several
layouts with benchmarks, and a sorted array with a jump table over it won.
That set took the place of `netipx.IPSet` but still used the `IPRange` of
netipx.

The package then grew to cover all of netipx, `IPRange` and every helper
function, so that a change of the import path is enough.

The code is not built from the netipx code. It was written against the
API and the documented behavior of netipx, and then checked against
netipx itself. Only the tests in `conformance/ported_test.go` come from
netipx.

## How it works

A set is one sorted array per address family. The array holds the points
where membership changes: the first address of each range and the first
address after it. An address is in the set if an odd count of those points
is at or below it.

A table over the top bits of the address tells a lookup where to start in
the array. The lookup then compares 4 entries. A part of the address
space that holds many ranges gets a table of its own.

Union, intersection and subtraction are each one pass over 2 arrays.

## License

ISC. See [LICENSE](LICENSE).

`conformance/ported_test.go` holds the `IPSet` tests of netipx. That file
is under the BSD 3-clause license of netipx, which is in
[conformance/LICENSE.netipx](conformance/LICENSE.netipx). The folder is a
module of its own, so the package that you import is ISC only.
