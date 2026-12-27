# netipz

A replacement for [netipx](https://pkg.go.dev/go4.org/netipx) with a fast
`IPSet`.

`netipx.IPSet` does a binary search over a slice of ranges for each
lookup. netipz indexes the range boundaries and needs only the standard
library.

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

In [benchmarks](bench/RESULTS.md) that requested 1 million ranges,
netipx took 7.5 to 73 times as long as netipz for batches of independent
random lookups. Most queries missed. When each lookup depended on the
previous result, netipx took 4.6 times as long on IPv6 and 18 times as
long on IPv4.

The largest gain came from the IPv4 test with 1 million requested
prefixes. Its range boundaries all fall on /24s and are dense enough
for a bitmap. At 100,000 prefixes, the boundaries are too sparse, so
netipz uses the regular jump table.

On the [Internet routing table](bench/RESULTS.md#adding-internal-routes),
adding 10,000 internal routes per family kept both bitmaps. Cold public
hits took 3.31 ns for IPv4 and 11.21 ns for IPv6. Internal hits took
6.19 ns and 10.44 ns, respectively.

The table shows median ns per `Contains` call in 3 runs on an Intel
Core Ultra 7 265K. Each lookup uses a new random address. The generator
uses prefix lengths like those in a routing table.

| Requested input          | netipx | netipz |
| ------------------------ | -----: | -----: |
| IPv4, 100,000 prefixes   | 111.70 |   4.81 |
| IPv4, 1,000,000 prefixes | 236.50 |   3.23 |
| IPv6, 100,000 prefixes   | 109.60 |  10.07 |
| IPv6, 1,000,000 prefixes | 247.10 |  32.59 |

At 1 million requested prefixes, netipz used 4.9 bytes per merged IPv4
range and 36.2 per IPv6 range. netipx used 48 bytes for both. On the
IPv4 input, `ContainsPrefix` took 6.15 ns per query in netipz and
4.27 ms in netipx.

Small sets have different trade-offs. An empty set used 176 bytes in
netipz and 24 in netipx. With 10 ranges, netipx returned `Ranges`
faster for both address families. At 1,000 ranges, netipx was faster
for IPv6. The IPv4 results varied between runs.

[bench/RESULTS.md](bench/RESULTS.md) covers build times, set operations
and other inputs. It also compares netipz with
[bart](https://github.com/gaissmai/bart) on an Internet routing table.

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

A set stores the points where membership changes, in order for each
address family. Each range contributes its first address and the address
after its last, if one exists. An address belongs to the set if an odd
number of these boundaries are at or below it.

A jump table uses the top bits of the address to find a starting point
in the array. A lookup usually compares 4 entries. A part of the address
space that holds many ranges gets a table of its own. For large, sparse
IPv6 sets, `Contains` can rule out an empty /14 before it reads the
jump table.

Large, dense sets can use bitmaps in place of the jump table. IPv4
stores one membership bit per /24. IPv6 starts with a /16 table and
checks smaller blocks down to /48 as needed. The bitmap uses exact
searches in IPv4 /16s and IPv6 /32s with finer boundaries. Large
groups of these boundaries share a jump table. If too many keys
need exact searches or the index would take too much space, netipz
uses a jump table for that family.

The bitmaps keep aligned boundaries as offsets within each /16.
`Ranges` converts them directly into the result. Union, intersection
and subtraction merge two arrays in one pass after expanding any
compact boundaries.

## License

ISC. See [LICENSE](LICENSE).

`conformance/ported_test.go` holds the `IPSet` tests of netipx. That file
is under the BSD 3-clause license of netipx, which is in
[conformance/LICENSE.netipx](conformance/LICENSE.netipx). The folder is a
module of its own, so the package that you import is ISC only.
