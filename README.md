# ipset

A fast replacement for the `IPSet` of [netipx](https://pkg.go.dev/go4.org/netipx).
Work in progress. The module path is a placeholder.

`IPSet` and `IPSetBuilder` have the names and signatures of the netipx
types, so a change of the import is the only change in most code:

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

The results are the same as netipx, with 2 exceptions:

- `ContainsRange` reports false for a range that is not valid. netipx can
  report true for a range with `From` after `To`.
- An error from `IPSetBuilder.IPSet` has no stack trace.

A fuzz test compares every operation with netipx. `bench/RESULTS.md` has
the benchmark numbers.

## License

ISC. See [LICENSE](LICENSE).

`netipx_port_test.go` holds the `IPSet` tests of netipx. That file is under
the BSD 3-clause license of netipx, which is in
[LICENSE.netipx](LICENSE.netipx).
