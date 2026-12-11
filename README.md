# netipz

A replacement for [netipx](https://pkg.go.dev/go4.org/netipx) with a fast
`IPSet`.

`netipx.IPSet` does a binary search over a slice of ranges for each
lookup. That gets slow when a set holds many networks. This package has
the whole API of netipx and answers `Contains` about 10 times faster. It
is a new implementation and needs only the standard library.

Work in progress. The module path is a placeholder, and there is no
release yet.

## Usage

Every exported name of netipx is here with the same signature: `IPSet`,
`IPSetBuilder`, `IPRange` and the helper functions. In most code the
import is the only change.

```go
var b netipz.IPSetBuilder
b.AddPrefix(netip.MustParsePrefix("10.0.0.0/8"))
b.RemovePrefix(netip.MustParsePrefix("10.1.0.0/16"))
s, err := b.IPSet()
if err != nil {
	return err
}
s.Contains(netip.MustParseAddr("10.2.3.4")) // true
```

A `netipz.IPRange` is not a `netipx.IPRange`. To pass a range to code
that still uses netipx, make a new one from `From` and `To`.

The package needs Go 1.26 or later.

## Performance

`Contains`, in ns per lookup, with a new random address on each lookup.
The sets hold prefixes with lengths like a routing table.

| Set | netipx | netipz |
| --- | ---: | ---: |
| IPv4, 100,000 prefixes | 111 | 6.5 |
| IPv4, 1,000,000 prefixes | 242 | 12.9 |
| IPv6, 100,000 prefixes | 109 | 12.9 |
| IPv6, 1,000,000 prefixes | 245 | 43.0 |

A set uses about 13 bytes per IPv4 range and 36 bytes per IPv6 range.
netipx uses 48 bytes for both. A set also has a fixed cost of 176 bytes,
against 24 for netipx, so a small set uses more memory than the netipx
set: one of fewer than about 6 IPv4 ranges or 12 IPv6 ranges. A build is 2 to 2.7 times faster than
netipx.

[bench/RESULTS.md](bench/RESULTS.md) has the full numbers. It covers other
input shapes, set sizes and query mixes, and it compares the package with
[bart](https://github.com/gaissmai/bart). The numbers are from one machine,
and the report says how they were measured.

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

All other results are the same. The module in `conformance/` runs the
`IPSet` tests of netipx. It also calls every function with the same input
in both packages, and a fuzz test compares every set operation:

```sh
cd conformance
go test -fuzz=FuzzAgainstNetipx -fuzztime=1m -fuzzminimizetime=1s .
```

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
