# Changes

## Unreleased

- `FromStdIPNet` no longer returns a wrong or invalid prefix with `ok` true
  if the mask does not have the length of the address. It now converts a
  16-byte mask for an IPv4 address, or returns `ok` false if the mask has
  fewer than 96 ones. It returns `ok` false for an IPv6 address with a
  4-byte mask. This differs from netipx.

## 0.1.0 - 2026-12-12

- First release. The package has the whole exported API of
  `go4.org/netipx`: `IPSet`, `IPSetBuilder`, `IPRange` and the helper
  functions. `README.md` lists the differences from netipx.
