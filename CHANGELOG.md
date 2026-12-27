# Changes

## 0.4.0 - 2026-12-27

- `IPSet.Contains` can stay fast on Internet routing tables with
  thousands of internal routes. The IPv4 and IPv6 bitmaps now handle
  more fine-grained routes. Some lookups on internal routes can
  take slightly longer.
- `IPSet.Ranges` builds IPv4 endpoints directly from bitmap offsets.
  On the table with 10,000 added routes per family, exporting all
  ranges took less time than in v0.3.0 on Go 1.27.5. It still took
  longer on Go 1.26.4.

## 0.3.0 - 2026-12-27

- `IPSet.Contains` can take less time and the set can use less memory
  on large routing tables where most boundaries fall on IPv4 /24s or
  IPv6 /48s. Both bitmaps can handle a mix of public and internal
  routes. Exporting ranges can take longer on these sets.
- `IPSetBuilder` sorts large, unordered IPv4 batches faster at the cost
  of 8 temporary bytes per input range.

## 0.2.0 - 2026-12-26

- `FromStdIPNet` no longer returns a wrong or invalid prefix with `ok` true
  if the mask does not have the length of the address. It now converts a
  16-byte mask for an IPv4 address, or returns `ok` false if the mask has
  fewer than 96 ones. It returns `ok` false for an IPv6 address with a
  4-byte mask. This differs from netipx.
- `IPSet.RemoveFreePrefix` returns `ok` true only if it removed a prefix. It
  skips IPv4 blocks for a length above 32. Before, it could return an invalid
  prefix and a set that did not change. This differs from netipx.
- `IPSet.Contains` can be faster on large IPv4 sets with dense,
  /24-aligned boundaries and on misses in empty /14s of large, sparse
  IPv6 sets. The indexes can use more memory.

## 0.1.0 - 2026-12-12

- First release. The package has the whole exported API of
  `go4.org/netipx`: `IPSet`, `IPSetBuilder`, `IPRange` and the helper
  functions. `README.md` lists the differences from netipx.
