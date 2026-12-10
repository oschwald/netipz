# netipz

A fast replacement for the `IPSet` of
[netipx](https://pkg.go.dev/go4.org/netipx).

`netipx.IPSet` does a binary search over a slice of ranges for each
lookup. That gets slow when a set holds many networks. This package keeps
the same API and answers `Contains` about 10 times faster.

Work in progress. The module path is a placeholder, and there is no
release yet.

## Usage

`IPSet` and `IPSetBuilder` have the names and signatures of the netipx
types. In most code the import is the only change.

```go
var b ipset.IPSetBuilder
b.AddPrefix(netip.MustParsePrefix("10.0.0.0/8"))
b.RemovePrefix(netip.MustParsePrefix("10.1.0.0/16"))
s, err := b.IPSet()
if err != nil {
	return err
}
s.Contains(netip.MustParseAddr("10.2.3.4")) // true
```

Ranges are still `netipx.IPRange` values, so the package depends on
netipx. It needs Go 1.26 or later.

## Performance

`Contains`, in ns per lookup, with a new random address on each lookup.
The sets hold prefixes with lengths like a routing table.

| Set | netipx | ipset |
| --- | ---: | ---: |
| IPv4, 100,000 prefixes | 111 | 6.5 |
| IPv4, 1,000,000 prefixes | 242 | 12.9 |
| IPv6, 100,000 prefixes | 109 | 12.9 |
| IPv6, 1,000,000 prefixes | 245 | 43.0 |

A set uses about 13 bytes per IPv4 range and 36 bytes per IPv6 range.
netipx uses 48 bytes for both. A build is 2 to 2.7 times faster than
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

All other results are the same. The package runs the `IPSet` tests of
netipx, and a fuzz test compares every operation with netipx:

```sh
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

`netipx_port_test.go` holds the `IPSet` tests of netipx. That file is under
the BSD 3-clause license of netipx, which is in
[LICENSE.netipx](LICENSE.netipx).
