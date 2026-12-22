# Benchmark results

This report compares netipz with 2 other packages:

- netipx: `go4.org/netipx`, the package that netipz replaces.
- bart: `github.com/gaissmai/bart`, a fast trie for IP prefixes. It is not
  a replacement for netipx. It is here as a second reference for lookup
  speed. The benchmark uses `bart.Lite` and inserts each range as its
  prefixes.

In every table, "netipz" is the exported `IPSet` and `IPSetBuilder` of this
package.

## Summary

- A lookup in netipz is 4 to 24 times faster than in netipx. The gain
  grows with the size of the set.
- A lookup is faster than bart in every measured batch case. bart is 11%
  faster in one case with one lookup at a time (IPv4, 1M ranges).
- A set of 1M ranges uses 13 bytes per IPv4 range and 36 per IPv6 range.
  netipx uses 48.
- Set operations, `Prefixes` and the range and prefix queries are faster
  than in netipx, most of them by more than 3 times.
- `Ranges` is slower than netipx on small sets and on IPv6 sets of up to
  1,000 ranges. See "Where netipz is not better".

## Environment

- CPU: Intel Core Ultra 7 265K, pinned to 4 performance cores
  (`taskset -c 2-5`, `GOMAXPROCS=4`)
- Go 1.27.5, linux/amd64
- `bart` v0.30.0, netipx at `3075585bcbeb`
- The 4 lookup tables under "Lookups" are from one session on 2026-12-12.
  Each number is the median of 5 passes with `-benchtime 300ms`.
- Every other table is from 2026-12-09, one pass for each number. An IPv6
  lookup in netipz became about 5% faster after that date.

No other CPU was measured, and no ARM CPU.

Input shapes:

- Singles: single addresses at random, as in a blocklist.
- BGP: aligned prefixes with lengths like a routing table.
- Unaligned: ranges with no prefix alignment, as in a GeoIP CSV.
- Clustered: 90% of the ranges in 4 small blocks.

The number after the shape is the count of ranges that the generator was
asked for.

## Lookups

All numbers are ns per `Contains` call.

### A batch with half hits

`BenchmarkContains` looks up a batch of 65,536 addresses in random order,
again and again. Half of them are in the set. Half of the misses are just
past the end of a range.

| Input                   | netipx | netipz | bart |
| ----------------------- | -----: | -----: | ---: |
| IPv4 Singles, 1,000     |   58.7 |    4.5 |  9.6 |
| IPv4 Singles, 100,000   |    113 |    5.4 | 30.6 |
| IPv4 Singles, 1M        |    251 |   11.1 | 60.3 |
| IPv4 BGP, 1,000         |   60.4 |    4.3 |  9.7 |
| IPv4 BGP, 100,000       |    114 |    5.4 | 26.4 |
| IPv4 BGP, 1M            |    238 |   10.3 | 28.4 |
| IPv4 Unaligned, 1,000   |   61.1 |    4.3 | 21.8 |
| IPv4 Unaligned, 100,000 |    115 |    5.5 | 51.8 |
| IPv4 Unaligned, 1M      |    256 |   11.6 | 99.6 |
| IPv4 Clustered, 1,000   |   57.5 |    8.0 | 16.1 |
| IPv4 Clustered, 100,000 |    109 |    9.5 | 23.6 |
| IPv4 Clustered, 1M      |    224 |   18.9 | 42.2 |
| IPv6 Singles, 1,000     |   59.6 |    6.5 | 11.5 |
| IPv6 Singles, 100,000   |    114 |   10.4 | 28.1 |
| IPv6 Singles, 1M        |    249 |   21.7 | 61.9 |
| IPv6 BGP, 1,000         |   58.0 |    6.5 | 11.3 |
| IPv6 BGP, 100,000       |    111 |   10.3 | 27.9 |
| IPv6 BGP, 1M            |    247 |   22.0 | 62.2 |
| IPv6 Unaligned, 1,000   |   60.1 |    6.2 | 70.2 |
| IPv6 Unaligned, 100,000 |    115 |   10.3 |  336 |
| IPv6 Unaligned, 1M      |    251 |   21.9 |  537 |
| IPv6 Clustered, 1,000   |   58.2 |   13.4 | 65.7 |
| IPv6 Clustered, 100,000 |    113 |   19.9 |  273 |
| IPv6 Clustered, 1M      |    233 |   33.6 |  498 |

netipz is 4.3 to 23 times faster than netipx, and 11.9 times in the
geometric mean. It is 1.75 to 33 times faster than bart, and 4.7 times in
the geometric mean. A trie is slow for ranges with no prefix alignment,
because each range becomes many prefixes.

### A new random address on each lookup

`BenchmarkContainsRandom` makes a new batch of random addresses for each
pass, with the timer stopped. The CPU cannot learn the queries, and the
caches hold only what earlier random lookups left there.

An IPv4 address is random over the whole space. An IPv6 address is random
in `2000::/3`. Almost every lookup is a miss: the hit rate is 0% to 1%,
except IPv4 BGP at 1M (9%) and IPv4 Unaligned at 100,000 (7%) and 1M (23%).

| Input                   | netipx | netipz | bart |
| ----------------------- | -----: | -----: | ---: |
| IPv4 Singles, 1,000     |   55.3 |    3.4 |  4.5 |
| IPv4 Singles, 100,000   |    112 |    4.7 | 17.4 |
| IPv4 Singles, 1M        |    242 |   10.3 | 26.4 |
| IPv4 BGP, 1,000         |   55.8 |    3.2 |  4.5 |
| IPv4 BGP, 100,000       |    112 |    4.7 | 20.8 |
| IPv4 BGP, 1M            |    234 |   10.0 | 21.4 |
| IPv4 Unaligned, 1,000   |   56.6 |    3.3 |  4.1 |
| IPv4 Unaligned, 100,000 |    111 |    4.7 | 25.0 |
| IPv4 Unaligned, 1M      |    246 |   10.8 | 44.2 |
| IPv4 Clustered, 1,000   |   40.1 |    2.7 |  5.2 |
| IPv4 Clustered, 100,000 |   83.6 |    3.5 |  6.6 |
| IPv4 Clustered, 1M      |    120 |    7.4 | 19.0 |
| IPv6 Singles, 1,000     |   54.6 |    5.0 |  5.5 |
| IPv6 Singles, 100,000   |    110 |    9.6 | 10.5 |
| IPv6 Singles, 1M        |    246 |   36.5 | 56.1 |
| IPv6 BGP, 1,000         |   53.3 |    5.0 |  5.5 |
| IPv6 BGP, 100,000       |    108 |    9.6 | 10.3 |
| IPv6 BGP, 1M            |    239 |   35.8 | 53.1 |
| IPv6 Unaligned, 1,000   |   54.1 |    5.0 |  5.4 |
| IPv6 Unaligned, 100,000 |    107 |    9.5 | 15.7 |
| IPv6 Unaligned, 1M      |    240 |   35.6 | 68.5 |
| IPv6 Clustered, 1,000   |   39.5 |    4.3 |  5.1 |
| IPv6 Clustered, 100,000 |   80.8 |    6.0 | 12.3 |
| IPv6 Clustered, 1M      |    114 |   12.6 | 18.6 |

netipz is 6.7 to 24 times faster than netipx, and 13.9 times in the
geometric mean. It is 1.07 to 5.3 times faster than bart, and 1.8 times in
the geometric mean. A random IPv6 miss leaves a trie after a few bits, so
bart is close for IPv6 sets of up to 100,000 ranges.

### One lookup at a time

In `BenchmarkLatency` the index of each query depends on the result of the
lookup before it, so the CPU cannot overlap lookups. BGP shape.

| Set           | netipx | netipz | bart |
| ------------- | -----: | -----: | ---: |
| IPv4, 1,000   |   60.7 |    8.7 | 16.6 |
| IPv4, 100,000 |    114 |   15.1 | 31.1 |
| IPv4, 1M      |    237 |   36.6 | 32.4 |
| IPv6, 1,000   |   58.3 |   11.3 | 17.3 |
| IPv6, 100,000 |    112 |   24.3 | 46.8 |
| IPv6, 1M      |    242 |   53.4 | 95.0 |

A lookup in netipz costs 1.7 to 3.6 times what it costs in a batch. bart
is 11% faster for IPv4 at 1M ranges.

### Small sets

Half of the queries are in the set.

| Ranges | IPv4 netipx | IPv4 netipz | IPv4 bart | IPv6 netipx | IPv6 netipz | IPv6 bart |
| -----: | ----------: | ----------: | --------: | ----------: | ----------: | --------: |
|      1 |         9.5 |         2.1 |       5.9 |        10.0 |         3.2 |       6.5 |
|      4 |        16.9 |         3.6 |       6.0 |        17.0 |         5.7 |       6.4 |
|     16 |        26.1 |         2.6 |       7.1 |        25.4 |         6.0 |      11.3 |
|     64 |        35.4 |         2.9 |       7.2 |        34.2 |         5.4 |      10.8 |
|    256 |        45.5 |         2.8 |      10.8 |        44.4 |         4.5 |      10.0 |

### Efficiency cores

`BenchmarkContains` on the efficiency cores of the same CPU, which are a
different design (`taskset -c 8-11`). BGP shape, a batch with half hits.
Measured on 2026-12-12, the median of 5 passes.

| Set         | netipx | netipz | bart |
| ----------- | -----: | -----: | ---: |
| IPv4, 1,000 |   87.1 |    6.6 | 16.8 |
| IPv4, 1M    |    312 |   11.8 | 49.8 |
| IPv6, 1,000 |   81.3 |    9.1 | 18.3 |
| IPv6, 1M    |    290 |   21.6 |  118 |

## Memory and build

Five iterations for each number.

| Input                 | Package | Bytes per range | Build, ns per range |
| --------------------- | ------- | --------------: | ------------------: |
| IPv4 BGP, 1M          | netipx  |            48.0 |                 318 |
| IPv4 BGP, 1M          | netipz  |            13.3 |                 119 |
| IPv6 BGP, 1M          | netipx  |            48.0 |                 307 |
| IPv6 BGP, 1M          | netipz  |            36.2 |                 149 |
| IPv4 Clustered, 1M    | netipz  |            18.8 |                 120 |
| IPv6 Clustered, 1M    | netipz  |            40.6 |                 154 |
| IPv6 Clustered, 1,000 | netipz  |            46.2 |                  76 |

bart used 710 to 820 bytes per range in an early pass.

## Builder and set operations

`BenchmarkOps` in `bench/ops_test.go`. IPv4 sets with lengths like a
routing table. IPv6 gave the same ranking.

"Per range" divides the time by the count of ranges in the first set. The
set for n = 1M holds 897,548 IPv4 ranges, because the generator cannot
place them all and ranges that touch join.

| Operation                                                          |     n |    netipx |   netipz |
| ------------------------------------------------------------------ | ----: | --------: | -------: |
| Add 1,000 sets of 10 ranges to a builder with n ranges, then build | 1,000 |    2.4 ms |   0.9 ms |
|                                                                    |    1M |    352 ms |   9.1 ms |
| Add 1 address and build again                                      | 1,000 |  0.026 ms | 0.009 ms |
|                                                                    |    1M |     39 ms |   7.9 ms |
| 50 single adds and 50 single removes in turn, then build           |    1M |  2,043 ms |   490 ms |
| Union of 2 sets, per range                                         |    1M |    476 ns |    26 ns |
| Intersect, per range                                               |    1M |    301 ns |    21 ns |
| Subtract, per range                                                |    1M |    176 ns |    26 ns |
| `Overlaps` with a set that shares no address, per range            | 1,000 | 11,045 ns |    17 ns |
| `ContainsPrefix`, IPv4, per query                                  |    1M |    3.3 ms |   8.6 ns |
| `OverlapsPrefix`, IPv4, per query                                  |    1M |    7.4 ms |   8.9 ns |
| `Ranges`, IPv4, per range                                          | 1,000 |    3.9 ns |   4.5 ns |
|                                                                    |    1M |   11.5 ns |   5.5 ns |
| `Ranges`, IPv6, per range                                          | 1,000 |    5.8 ns |   6.8 ns |
|                                                                    |    1M |   11.5 ns |   7.2 ns |
| `Prefixes`, IPv4, per range                                        |    1M |     46 ns |    11 ns |
| `Prefixes`, IPv6, per range                                        |    1M |     49 ns |    15 ns |

- netipx scans every range for `ContainsRange`, `OverlapsRange` and the
  prefix forms, and compares every pair of ranges for `Overlaps`. One
  `Overlaps` call on 2 sets of 100,000 ranges took 110 seconds. netipz
  does one lookup for a range or prefix query and one merge for
  `Overlaps`.
- netipx stores the ranges, so `Ranges` is a copy. netipz stores integers
  and makes each address.

## Every function against netipx

`BenchmarkAPI` in `bench/api_test.go` calls every exported function and
method of both packages with the same input. It has 216 cases and reports
time and allocations.

```sh
cd bench
go test -run '^$' -bench API -benchtime 150ms -count 3
```

No case allocates more than netipx.

The functions that are not part of `IPSet` have 72 cases. The largest
gains:

| Function                                      |                netipx |              netipz |
| --------------------------------------------- | --------------------: | ------------------: |
| `AddrNext`, `AddrPrior`, IPv6                 |               12.9 ns |              1.5 ns |
| `RangeOfPrefix`, IPv4                         |               16.6 ns |              5.2 ns |
| `PrefixLastIP`, IPv4                          |                6.8 ns |              2.6 ns |
| `IPRange.Prefix`, IPv4                        |               19.3 ns |              6.4 ns |
| `IPRange.AppendPrefixes`, IPv4, many prefixes |                400 ns |              153 ns |
| `IPRange.String`, IPv4                        | 120 ns, 5 allocations | 23 ns, 1 allocation |
| `IPRange.IsValid`                             |                4.2 ns |              3.2 ns |

The conversions from `net.IP` and `net.IPNet`, the parsers and the text
marshalers take the same time in both packages, because both call the
same standard library functions.

The `IPSet` and `IPSetBuilder` methods have 144 cases, on sets of 10 and
1,000 ranges. With a hit in a set of 1,000 ranges, `ContainsRange` takes
9.8 ns for IPv4 and 9.3 ns for IPv6. netipx takes 3.6 µs and 0.26 µs.

## Where netipz is not better

- `Ranges` is 1.15 times slower than netipx for IPv4 sets of 10 and 1,000
  ranges, and 1.4 times slower for 10 IPv6 ranges. For 1,000 IPv6 ranges
  it was 1.17 to 1.4 times slower in different runs. The table under
  "Builder and set operations" has the run with 1.17. At 1M ranges it is
  faster.
- `ComparePrefix` took 3.7 ns against 3.4 ns for netipx in the last pass
  and 3.2 ns one commit earlier, with the same code. The time depends on
  the address that the linker gives the function.
- `ParseIPRange` is 2% to 3% slower.
- An `IPSet` has a fixed cost of 176 bytes, against 24 for netipx.
- One lookup at a time in an IPv4 set of 1M ranges is 11% slower than
  bart.

### A set made to defeat the jump tables

`nestedRanges` in `bench/ops_test.go` makes a set in which each table has
one address alone and every other address in one bucket. A lookup walks at
most 3 tables and then does a binary search. ns per lookup, and bytes per
range:

| Set           | netipx | netipz | netipx bytes | netipz bytes |
| ------------- | -----: | -----: | -----------: | -----------: |
| IPv4, 100     |     37 |     19 |           51 |           34 |
| IPv4, 1,000   |     57 |    7.5 |           49 |           24 |
| IPv6, 100     |     37 |     25 |           52 |           57 |
| IPv6, 1,000   |     60 |     33 |           49 |           48 |
| IPv6, 100,000 |    112 |     93 |           48 |           49 |
| IPv6, 1M      |    242 |    187 |           48 |           45 |

For this input netipz stays faster than netipx, by 17% to 45% for IPv6.
The 57 bytes per range for 100 IPv6 addresses and the 49 for 100,000 are
the only measured cases above netipx in memory. No proof says that this
input is the worst one. From 100,000 addresses no such IPv4 set exists.

## What we tried

A set in netipz is a sorted array of the boundaries of its ranges, with a
jump table from the top bits of an address to a place in the array. The
work started as a comparison of layouts for a faster `IPSet`.

What made lookups fast, in order of effect:

1. **The IPv6 key conversion.** `netip.Addr.As16` returns an array, and
   the copy of that array stalls the CPU. `Addr.AsSlice` does not. This
   change alone halved every IPv6 number.
2. **A short window in place of a search.** A lookup reads one table
   entry, then counts the boundaries at or below the key in 4 array
   entries. A CPU runs many lookups at the same time only if few
   instructions wait on each cache miss.
3. **A jump table inside a full bucket.** A bucket with more than 32
   boundaries gets a table of its own on the next bits of the key. This
   made IPv6 Clustered at 1M 3 times faster.
4. **A search with no branch** where a search is still needed.

What did not help, or lost:

- A plain binary search over the boundary array, with no table.
- A 16-entry window with a smaller table. It was 2 to 3 times slower.
- A table of more than one bucket for each boundary. The table then falls
  out of the L2 cache.
- `netipds` and an in-memory MMDB as the set. Both were slower than netipx
  on most inputs, and used 217 and 540 to 1,050 bytes per range.
- A builder that merged each added set at once. Many small `AddSet` calls
  on a large builder were 14 times slower than netipx. The builder now
  keeps small additions for one later merge.
- A first version of `Ranges` that made each range and then copied it. It
  took 16 ns per IPv4 range and 31 ns per IPv6 range.
