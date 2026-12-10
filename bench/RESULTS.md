# Benchmark results

Status: preliminary. Each number is from one benchmark pass
(`-benchtime 300ms -count 1`), so differences under about 15% mean nothing.
The final report needs `-count 10` and `benchstat`.

## Environment

- CPU: Intel Core Ultra 7 265K, `GOMAXPROCS=4`
- Go 1.27.5, linux/amd64
- `bart` v0.30.0, `netipds` v0.1.11, `mmdbwriter` v1.2.0,
  `maxminddb-golang` v2.9.1, netipx at `3075585bcbeb`
- Date: 2026-12-09

## What was measured

`Contains` over a batch of 65,536 addresses, half of them in the set, in
random order. The table shows ns per lookup for 2 of the 4 input shapes:

- BGP: aligned prefixes with lengths like a routing table.
- Unaligned: ranges with no prefix alignment, as in a GeoIP CSV.

| Implementation | What it is |
| --- | --- |
| netipx | `netipx.IPSet` |
| array | Candidate A: sorted boundary array, binary search |
| jump | Candidate B: the array plus a jump table on the top bits |
| bart | `bart.Lite`, each range inserted as its prefixes |
| netipds | `netipds.PrefixSet`, each range inserted as its prefixes |
| mmdb | `mmdbwriter` tree read by `maxminddb-golang` from memory |

The netipx, netipds, and mmdb columns are from the first pass. The array
column is from the first pass for IPv6, and from a later pass with the
branch-free search for IPv4. The jump and bart columns are from the latest
passes.

## Contains, ns per lookup

| Input | netipx | array | jump | bart | netipds | mmdb |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| IPv4 BGP, 1,000 | 58 | 15 | 13 | 10 | 46 | 63 |
| IPv4 BGP, 100,000 | 116 | 35 | 14 | 27 | 105 | 86 |
| IPv4 BGP, 1M | 237 | 63 | 22 | 31 | 280 | 143 |
| IPv4 Unaligned, 1,000 | 63 | 15 | 13 | 22 | 63 | 76 |
| IPv4 Unaligned, 100,000 | 114 | 35 | 15 | 58 | 208 | 128 |
| IPv4 Unaligned, 1M | 256 | 64 | 23 | 119 | 480 | 296 |
| IPv6 BGP, 1,000 | 57 | 49 | 22 | 12 | 52 | 108 |
| IPv6 BGP, 100,000 | 117 | 88 | 33 | 29 | 125 | 163 |
| IPv6 BGP, 1M | 239 | 188 | 95 | 76 | 333 | 334 |
| IPv6 Unaligned, 1,000 | 59 | 51 | 22 | 69 | 71 | 275 |
| IPv6 Unaligned, 100,000 | 119 | 92 | 33 | 361 | 274 | 438 |
| IPv6 Unaligned, 1M | 248 | 186 | 80 | 597 | 569 | 747 |

The Clustered shape puts 90% of the ranges in 4 small blocks. It is the
worst case for the jump table:

| Input | netipx | array | jump | bart |
| --- | ---: | ---: | ---: | ---: |
| IPv4 Clustered, 100,000 | 112 | 34 | 29 | 25 |
| IPv4 Clustered, 1M | 225 | 62 | 40 | 43 |
| IPv6 Clustered, 100,000 | 113 | 90 | 68 | 260 |
| IPv6 Clustered, 1M | 238 | 184 | 160 | 526 |

## Memory and build, from the smoke pass

One iteration per cell, IPv6 Clustered input. These are rough.

| Implementation | Bytes per range | Build, ns per range at 1M |
| --- | ---: | ---: |
| netipx | 48 | 299 |
| array | 32 | 152 |
| bart | 710 to 820 | 983 |
| netipds | 217 | 1254 |
| mmdb | 540 to 1050 | 6578 |

The jump table adds about 1 byte per range to the array.

## What stands out

- The jump table is 5 to 11 times faster than netipx on IPv4 and 2.5 to 3.5
  times faster on IPv6, except IPv6 Clustered, where it is 1.5 times faster.
- Against `bart`, the jump table wins on IPv4 at 100,000 ranges and more, and
  on every unaligned input. `bart` wins on sets of 1,000 ranges, and by about
  25% on aligned IPv6 at 1M ranges.
- `bart` is 3 to 11 times slower than the jump table on unaligned IPv6. A
  range that is not a prefix becomes many prefixes.
- `netipds` and the in-memory MMDB are slower than the plain array on every
  input.
- The jump table does little for IPv6 Clustered. All of a cluster lands in a
  few buckets. A layout that does not depend on the key distribution
  (Eytzinger or static B-tree) is the next thing to try for IPv6.
- Branches matter more than the layout at small sizes. A branch-free search
  took the IPv4 array from 36 ns to 14 ns at 1,000 ranges. The same change
  made IPv6 slower at 100,000 ranges and more, so IPv6 keeps the branching
  search outside small buckets.
