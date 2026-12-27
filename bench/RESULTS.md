# Benchmark results

We compared lookup time, build time and memory use across netipz,
netipx, `bart.Lite` and `bart.LiteFrozen` on generated IPv4 and IPv6 ranges.

- netipz had the lowest median lookup time in 21 of 24 batches with a
  50% hit rate and in 12 of 24 tests with fresh random addresses.
- On the Internet routing table, public hits took about the same time
  with and without 10,000 internal routes per family. The original
  table has /24-aligned IPv4 and /48-aligned IPv6 boundaries.
- At 1 million requested ranges, netipz built each of the 4 sets in
  the least time per merged range. It used the least memory in 3 of
  those tests. LiteFrozen used less for clustered IPv4 ranges.
- An empty set retained 24 bytes in netipx and 176 in netipz. With 10
  ranges, netipx returned `Ranges` faster for both address families.
  At 1,000 ranges, netipx was faster for IPv6. The IPv4 results varied.

## Test setup

On 2026-12-27 we used Go 1.27.5 on linux/amd64 with `GOAMD64=v1`.
We tested one CPU, an Intel Core Ultra 7 265K. Times and memory figures
are medians. Lower numbers are better.

| Name           | Package and type                                   | Lookup benchmark name |
| -------------- | -------------------------------------------------- | --------------------- |
| netipx         | `go4.org/netipx` at `3075585bcbeb`, `IPSet`        | `impl=netipx`         |
| netipz         | This package's exported `IPSet` and `IPSetBuilder` | `impl=public`         |
| Lite (mutable) | `github.com/gaissmai/bart` v0.32.1, `Lite`         | `impl=bart`           |
| LiteFrozen     | The same version of bart, immutable `LiteFrozen`   | `impl=bart-frozen`    |

For generated inputs, the benchmarks give ranges to the set builders.
For bart, they split each range into prefixes and insert them into
`Lite`. For LiteFrozen they then call `Lite.Freeze()` directly.
Build times include these steps. Lookup times exclude them.

## Internet routing table

[iprbench at fdda852](https://github.com/gaissmai/iprbench/tree/fdda852)
uses a bgp.tools snapshot of 1,342,524 routes, with 1,079,475 IPv4
routes and 263,049 IPv6 routes. We used one performance core and
rotated the order of the benchmarks between runs. Other cores also
ran tests during part of the measurement.

### Lookups

netipz had the lower median lookup time in 11 of 12 cases.
LiteFrozen was faster on Zipf IPv6 misses.

This table favors both netipz bitmaps. All IPv4 range boundaries
fall on /24s and all IPv6 boundaries fall on /48s. The IPv4 bitmap
checks one bit per /24. The IPv6 index can answer a lookup at /16,
then checks smaller blocks only as needed. On a mixed table that
still qualifies for a bitmap, only the IPv4 /16s or IPv6 /32s with
finer boundaries need exact searches.

Each time is in ns per `Contains` call from 5 runs of 250 ms.
Zipf gives popular addresses more queries than other addresses.
In cold mode, iprbench cycles through 1,048,576 addresses per case in
random order. Both sets returned the expected answer for all 4,194,304
cold probes. The prefixes from netipz matched the aggregated prefixes
from bart.

| Lookup    | Cold netipz | Cold LiteFrozen | Warm netipz | Warm LiteFrozen | Zipf netipz | Zipf LiteFrozen |
| --------- | ----------: | --------------: | ----------: | --------------: | ----------: | --------------: |
| IPv4 hit  |        3.17 |            4.12 |        2.71 |            4.63 |        3.08 |            3.93 |
| IPv4 miss |        2.94 |            4.02 |        2.53 |            4.53 |        2.96 |            3.85 |
| IPv6 hit  |       11.06 |           15.42 |       11.46 |           14.76 |       11.38 |           15.93 |
| IPv6 miss |        2.89 |            3.19 |        2.38 |            3.45 |        3.16 |            3.04 |

### Memory and build time per input route

The last two columns give bytes retained per **input route**. We measured
each size 3 times after garbage collection. The sample uses the first
1 million routes in the shuffled snapshot.

| Input routes | Merged ranges | netipz | LiteFrozen |
| -----------: | ------------: | -----: | ---------: |
|    1,000,000 |       238,291 |  3.490 |      3.515 |
|    1,342,524 |       141,576 |  2.154 |      2.368 |

The extra routes fill gaps between ranges. The full table has fewer
merged ranges than the sample. Both libraries used about 3.5 bytes
per input route on the sample. We also measured the full table with
`common.HeapDelta`, using `Lite.Freeze()` for LiteFrozen.

On the full table, a build took 62.71 ns per input route for netipz
and 116.2 ns for LiteFrozen. We ran 3 builds per pass for 3 passes.
Builds of large, unordered IPv4 batches use 8 temporary bytes per
input range for sorting. With `-benchmem`, the full build allocated
124.67 MB in netipz and 67.54 MB in LiteFrozen. These totals include
temporary allocations.

### Adding internal routes

The `tier1-internal` benchmark in iprbench adds 1,000 or 10,000 routes
**per family** to the full table. It puts IPv4 routes in 10.0.0.0/8
and IPv6 routes in one unique local /48. The times are in ns per
cold `Contains` call over 5 runs of 250 ms. Public hits match the
original routes. Internal hits match the added routes.

| Added per family | Lookup | Public netipz | Public LiteFrozen | Internal netipz | Internal LiteFrozen | Miss netipz | Miss LiteFrozen |
| ---------------: | ------ | ------------: | ----------------: | --------------: | ------------------: | ----------: | --------------: |
|            1,000 | IPv4   |          3.17 |              4.09 |            9.13 |                7.80 |        3.13 |            4.01 |
|            1,000 | IPv6   |         11.26 |             15.49 |           10.94 |               14.32 |        3.20 |            3.36 |
|           10,000 | IPv4   |          3.20 |              4.04 |            6.11 |                8.95 |        3.29 |            4.01 |
|           10,000 | IPv6   |         11.26 |             15.32 |           10.40 |               15.27 |        3.18 |            2.94 |

Both bitmaps stayed in use. At 10,000 added routes per family, netipz
used a shared jump table for the IPv4 /16s with finer boundaries.
The IPv6 bitmap stores offsets only for /16s with boundaries. For a
/32 with finer routes, it also stores two offsets into the list of
/48 boundaries. A lookup skips that search if the /32 has no interior
/48 boundaries or the address falls outside them.

### Adding routes to one family at a time

Our local `BenchmarkRouteMix` adds routes to the snapshot and repeats the
original cold hits for that address family. It also times 1,048,576
hits on the added routes. Each query uses the first address of a
randomly chosen prefix. The two rows without added routes share one
build. The times are medians of 5 runs of 150 ms.

| Routes added                 | Original hits, ns | Internal hits, ns | Build, ns/route | Retained B/route |
| ---------------------------- | ----------------: | ----------------: | --------------: | ---------------: |
| None, IPv4 hits              |              3.06 |                   |           63.88 |            2.154 |
| 1,000 prefixes in 10.0.0.0/8 |              3.22 |              9.00 |           70.68 |            2.167 |
| None, IPv6 hits              |             10.73 |                   |           63.88 |            2.154 |
| 1,000 /64s in fd12:3456::/32 |             10.86 |             10.42 |           74.60 |            2.187 |
| fd00::/8                     |             10.87 |                   |           71.18 |            2.161 |

The IPv4 mix follows [issue #12](https://github.com/oschwald/netipz/issues/12).
It adds 300 hosts, 300 links, 200 smaller subnets and 200 /24s.
The set kept both bitmaps in each test. More widely scattered fine
routes can send enough keys to the exact search that netipz chooses
a jump table for that family instead.

### Exporting ranges

On the full table, `IPSet.Ranges` took 1.67 ms to return 141,576
ranges. It made one allocation of 6,799,360 bytes for the result.
The median covers 7 runs of 500 ms. For /24-aligned IPv4 blocks,
netipz builds both endpoints from the /16 prefix and the third
octet of each boundary. `Prefixes` and builder operations that read a set
can still allocate temporary boundary arrays. When both sets use a
bitmap for the same family, `Overlaps` can expand the smaller index.

## Generated ranges

For the main comparison, we ran each test 3 times with
`-benchtime=100ms` and `GOMAXPROCS=2`. Four groups ran on separate pairs of
performance cores. The API and set operations overlapped with the
batch and random lookups. The efficiency test used 2 efficiency cores.
Small differences can reflect contention on the same CPU.

The input size is the requested number of ranges. 1M means 1,000,000.
The generator can return fewer ranges, and the builders merge adjacent
ranges.

| Shape     | Input                                                       |
| --------- | ----------------------------------------------------------- |
| Singles   | Random single addresses                                     |
| BGP       | Aligned prefixes with lengths like those in a routing table |
| Unaligned | Ranges without prefix alignment, as in a GeoIP CSV          |
| Clustered | 90% of ranges in 4 small blocks                             |

### A batch with half hits

`BenchmarkContains` repeats the same batch of 65,536 addresses in
random order. Each address has a 50% chance of a hit. About half the
misses fall just past a range. All lookup tables give ns per
`Contains` call.

| Input                   | netipx | netipz | Lite (mutable) | LiteFrozen |
| ----------------------- | -----: | -----: | -------------: | ---------: |
| IPv4 Singles, 1,000     |  59.81 |   4.80 |           8.37 |       8.53 |
| IPv4 Singles, 100,000   | 116.20 |   5.58 |          28.85 |      16.48 |
| IPv4 Singles, 1M        | 278.20 |  12.44 |         102.40 |      40.90 |
| IPv4 BGP, 1,000         |  60.78 |   4.43 |           8.42 |       8.55 |
| IPv4 BGP, 100,000       | 118.00 |   5.54 |          22.17 |       6.74 |
| IPv4 BGP, 1M            | 269.30 |   3.21 |          34.37 |       5.82 |
| IPv4 Unaligned, 1,000   |  61.36 |   4.45 |          19.04 |      10.19 |
| IPv4 Unaligned, 100,000 | 119.20 |   5.77 |          59.39 |      17.86 |
| IPv4 Unaligned, 1M      | 293.80 |  13.88 |         110.70 |      27.11 |
| IPv4 Clustered, 1,000   |  57.72 |   8.18 |          15.20 |       7.02 |
| IPv4 Clustered, 100,000 | 114.30 |  10.25 |          21.29 |       8.68 |
| IPv4 Clustered, 1M      | 275.00 |  22.36 |          45.90 |      14.04 |
| IPv6 Singles, 1,000     |  61.37 |   6.80 |           9.08 |       9.53 |
| IPv6 Singles, 100,000   | 118.80 |  11.44 |          24.72 |      13.70 |
| IPv6 Singles, 1M        | 278.00 |  23.87 |         122.00 |      47.61 |
| IPv6 BGP, 1,000         |  58.51 |   6.85 |           8.97 |       9.44 |
| IPv6 BGP, 100,000       | 116.10 |  11.54 |          24.70 |      13.83 |
| IPv6 BGP, 1M            | 305.30 |  30.52 |         120.10 |      47.34 |
| IPv6 Unaligned, 1,000   |  61.03 |   6.59 |          20.63 |      12.25 |
| IPv6 Unaligned, 100,000 | 118.80 |  11.37 |         134.80 |      49.21 |
| IPv6 Unaligned, 1M      | 287.30 |  26.79 |         241.40 |     148.50 |
| IPv6 Clustered, 1,000   |  59.03 |  13.91 |          23.96 |      15.63 |
| IPv6 Clustered, 100,000 | 116.00 |  20.50 |          93.79 |      36.70 |
| IPv6 Clustered, 1M      | 258.50 |  41.31 |         278.20 |     182.90 |

### A new random address on each lookup

`BenchmarkContainsRandom` generates each batch with the timer stopped.
It draws IPv4 addresses from the whole address space and IPv6 addresses
from `2000::/3`. At 1M BGP prefixes, 8.8% of IPv4 queries and 0.09%
of IPv6 queries hit the set.

netipz had the lowest median lookup time in 12 cases, LiteFrozen in 10
and Lite in 2.

| Input                   | netipx | netipz | Lite (mutable) | LiteFrozen |
| ----------------------- | -----: | -----: | -------------: | ---------: |
| IPv4 Singles, 1,000     |  56.44 |   3.50 |           4.04 |       4.23 |
| IPv4 Singles, 100,000   | 115.30 |   4.87 |          16.61 |       7.93 |
| IPv4 Singles, 1M        | 283.90 |  14.00 |          33.12 |      15.71 |
| IPv4 BGP, 1,000         |  56.34 |   3.36 |           3.94 |       4.11 |
| IPv4 BGP, 100,000       | 115.50 |   4.92 |          17.14 |       7.45 |
| IPv4 BGP, 1M            | 257.80 |   3.26 |          24.56 |       6.02 |
| IPv4 Unaligned, 1,000   |  56.46 |   3.44 |           4.54 |       3.14 |
| IPv4 Unaligned, 100,000 | 115.90 |   4.90 |          23.24 |       9.61 |
| IPv4 Unaligned, 1M      | 293.70 |  13.69 |          56.48 |      24.55 |
| IPv4 Clustered, 1,000   |  41.34 |   2.93 |           5.66 |       3.30 |
| IPv4 Clustered, 100,000 |  86.53 |   3.70 |           6.16 |       4.37 |
| IPv4 Clustered, 1M      | 125.70 |   7.91 |          23.42 |       9.54 |
| IPv6 Singles, 1,000     |  55.20 |   5.36 |           4.70 |       4.98 |
| IPv6 Singles, 100,000   | 113.10 |  10.24 |          10.65 |       5.66 |
| IPv6 Singles, 1M        | 265.70 |  41.17 |          59.59 |      38.83 |
| IPv6 BGP, 1,000         |  54.74 |   5.36 |           4.69 |       4.98 |
| IPv6 BGP, 100,000       | 112.50 |  10.15 |          11.07 |       5.54 |
| IPv6 BGP, 1M            | 286.50 |  39.86 |          61.89 |      39.28 |
| IPv6 Unaligned, 1,000   |  55.11 |   5.33 |           4.83 |       3.17 |
| IPv6 Unaligned, 100,000 | 113.70 |  10.33 |          16.56 |       8.18 |
| IPv6 Unaligned, 1M      | 285.70 |  40.18 |          79.48 |      40.06 |
| IPv6 Clustered, 1,000   |  41.09 |   4.62 |           5.40 |       2.72 |
| IPv6 Clustered, 100,000 |  84.57 |   4.37 |          14.02 |       9.65 |
| IPv6 Clustered, 1M      | 118.20 |   8.16 |          23.62 |       7.76 |

At 100,000 IPv6 BGP prefixes, a random lookup took 5.54 ns with
LiteFrozen and 10.15 ns with netipz. With half hits on the same set,
netipz took 11.54 ns and LiteFrozen took 13.83 ns.

### One lookup at a time

`BenchmarkLatency` uses the BGP input and the same mix of hits and misses
as the first batch. Each result determines the index of the next query,
so the CPU cannot overlap lookups.

| Input         | netipx | netipz | Lite (mutable) | LiteFrozen |
| ------------- | -----: | -----: | -------------: | ---------: |
| IPv4, 1,000   |  61.78 |   8.87 |          16.07 |      16.60 |
| IPv4, 100,000 | 119.00 |  15.51 |          27.03 |      20.54 |
| IPv4, 1M      | 261.80 |  14.36 |          34.87 |      22.46 |
| IPv6, 1,000   |  59.72 |  11.70 |          16.00 |      17.16 |
| IPv6, 100,000 | 116.30 |  25.46 |          50.03 |      31.44 |
| IPv6, 1M      | 279.20 | 122.90 |         239.50 |     158.80 |

On the 1M IPv4 set, a lookup in netipz took 14.36 ns in this test
and 3.21 ns in the batch. On the 1M IPv6 set the times were
122.90 ns and 30.52 ns.

### Small sets

`BenchmarkSmall` uses BGP prefixes and batches with half hits.
Lite had the lowest median for 4 IPv6 prefixes. netipz had the lowest
median for the other 9 inputs.

| Input     | netipx | netipz | Lite (mutable) | LiteFrozen |
| --------- | -----: | -----: | -------------: | ---------: |
| IPv4, 1   |   9.67 |   2.34 |           5.25 |       5.56 |
| IPv4, 4   |  17.57 |   3.84 |           5.23 |       5.55 |
| IPv4, 16  |  26.99 |   2.83 |           6.23 |       6.52 |
| IPv4, 64  |  36.48 |   3.14 |           6.28 |       6.57 |
| IPv4, 256 |  46.70 |   3.05 |           9.16 |       9.60 |
| IPv6, 1   |  10.33 |   3.69 |           5.40 |       5.78 |
| IPv6, 4   |  17.66 |   7.13 |           5.31 |       5.72 |
| IPv6, 16  |  25.50 |   6.68 |           9.19 |       9.67 |
| IPv6, 64  |  35.04 |   5.73 |           8.66 |       9.23 |
| IPv6, 256 |  45.26 |   4.82 |           7.95 |       8.68 |

### Efficiency cores

We repeated the BGP batch with half hits on 2 efficiency cores of the
same CPU.

| Input           | netipx | netipz | Lite (mutable) | LiteFrozen |
| --------------- | -----: | -----: | -------------: | ---------: |
| IPv4 BGP, 1,000 |  87.57 |   6.60 |          17.62 |      16.12 |
| IPv4 BGP, 1M    | 355.60 |   3.77 |         105.50 |      23.60 |
| IPv6 BGP, 1,000 |  80.64 |   9.90 |          16.59 |      15.39 |
| IPv6 BGP, 1M    | 334.20 |  27.53 |         268.10 |     196.90 |

### Memory and build time per merged range

`BenchmarkBuild` divides time and memory by the number of **merged
ranges**. The 1M IPv4 BGP input produces 970,839 prefixes that merge
into 897,548 ranges. The 1M IPv6 Clustered input produces 1,000,000
ranges that take 2,265,153 prefixes to cover. The Internet routing
table uses bytes per input route.

The first table gives retained heap bytes per merged range after
garbage collection. It includes the lookup function and the finished
set. It excludes temporary allocations during the build.

| Input                 | netipx | netipz | Lite (mutable) | LiteFrozen |
| --------------------- | -----: | -----: | -------------: | ---------: |
| IPv4 BGP, 1M          |   48.0 |    4.9 |           32.2 |        6.5 |
| IPv6 BGP, 1M          |   48.0 |   36.2 |           75.5 |       40.0 |
| IPv4 Clustered, 1M    |   48.0 |   18.6 |           57.4 |       17.1 |
| IPv6 Clustered, 1,000 |   49.2 |   45.8 |          235.7 |      380.7 |
| IPv6 Clustered, 1M    |   48.0 |   40.6 |          233.6 |      117.8 |

The second table gives build time in ns per merged range.

| Input                 | netipx | netipz | Lite (mutable) | LiteFrozen |
| --------------------- | -----: | -----: | -------------: | ---------: |
| IPv4 BGP, 1M          |  358.8 |   39.5 |          148.5 |      161.9 |
| IPv6 BGP, 1M          |  343.0 |  181.1 |          220.4 |      328.8 |
| IPv4 Clustered, 1M    |  378.8 |   45.8 |          332.1 |      402.4 |
| IPv6 Clustered, 1,000 |  136.9 |   85.8 |          263.7 |      499.4 |
| IPv6 Clustered, 1M    |  362.9 |  183.0 |          595.0 |    1,333.0 |

An empty set retained 176 bytes in netipz and 24 bytes in netipx.
`BenchmarkEmptySet` keeps 100,000 empty sets live across garbage
collection. It reports the increase in heap bytes divided by the
set count as `B/set`.

### Builder and set operations

`BenchmarkOps` uses IPv4 BGP inputs unless the row says IPv6.
For operations on two sets, the first set supplies the range count.
Each small set has 10 single addresses. For changes to an existing
builder, the timer stops while the benchmark clones it.

| Operation                                           | Input |       netipx |    netipz |
| --------------------------------------------------- | ----: | -----------: | --------: |
| Add 1,000 small sets and build, total               | 1,000 |      2.60 ms |  0.848 ms |
| Add 1,000 small sets and build, total               |    1M |    411.10 ms |  11.89 ms |
| Add one address and rebuild, total                  | 1,000 |     0.027 ms |  0.009 ms |
| Add one address and rebuild, total                  |    1M |     57.20 ms |   8.58 ms |
| Alternate 50 adds and 50 removes, then build, total |    1M |  2,618.00 ms | 517.60 ms |
| Union, per range                                    |    1M |    566.10 ns |  32.97 ns |
| Intersection, per range                             |    1M |    405.70 ns |  28.03 ns |
| Subtraction, per range                              |    1M |    222.40 ns |  34.29 ns |
| `Overlaps` on disjoint sets, per range              | 1,000 | 11,401.00 ns |  17.01 ns |
| `ContainsPrefix`, per query                         |    1M |      4.27 ms |   6.15 ns |
| `OverlapsPrefix`, per query                         |    1M |      7.75 ms |   5.22 ns |
| `Ranges`, IPv4, per range                           | 1,000 |      7.68 ns |   6.96 ns |
| `Ranges`, IPv4, per range                           |    1M |     13.48 ns |   6.67 ns |
| `Ranges`, IPv6, per range                           | 1,000 |      8.02 ns |   9.44 ns |
| `Ranges`, IPv6, per range                           |    1M |     13.38 ns |   9.23 ns |
| `Prefixes`, IPv4, per range                         |    1M |     59.25 ns |  19.71 ns |
| `Prefixes`, IPv6, per range                         |    1M |     62.43 ns |  25.40 ns |

The prefix benchmarks use 4,096 queries per batch. netipx scans ranges
for these queries. netipz checks the bitmap or compares boundary counts
at the ends of the prefix. The `Overlaps` test uses disjoint sets so it cannot
stop at the first match.

### API calls and allocations

`BenchmarkAPI` compares netipz (`impl=netipz`) with netipx in 216 cases.
In each case, netipz made the same number of allocations as netipx
or fewer. For example, `IPRange.String` allocated once for an IPv4
range in netipz and 5 times in netipx.

The table gives ns per call for selected cases. `IPRange.Prefix`
gets a range that fits one prefix. `AppendPrefixes` gets a range that
needs many. The `ContainsRange` queries hit in sets of 1,000 ranges.

| Call                           |   netipx | netipz |
| ------------------------------ | -------: | -----: |
| `AddrNext`, IPv6               |    13.35 |   1.56 |
| `AddrPrior`, IPv6              |    13.33 |   1.36 |
| `RangeOfPrefix`, IPv4          |    17.05 |   4.93 |
| `PrefixLastIP`, IPv4           |     7.00 |   2.42 |
| `IPRange.Prefix`, IPv4         |    19.79 |   6.43 |
| `IPRange.AppendPrefixes`, IPv4 |   407.90 | 156.00 |
| `IPRange.String`, IPv4         |   120.30 |  23.90 |
| `IPRange.IsValid`, IPv4        |     4.28 |   3.31 |
| `ParseIPRange`, IPv4           |    24.97 |  26.39 |
| `ParseIPRange`, IPv6           |    69.01 |  69.30 |
| `IPSet.ContainsRange`, IPv4    | 3,654.00 |  10.28 |
| `IPSet.ContainsRange`, IPv6    |   262.40 |   9.96 |

### Exporting 1,000 generated ranges

`BenchmarkAPI` and `BenchmarkOps` use the same BGP ranges and seed.
The first reports time per call and the second reports time per
stored range. We timed `Ranges` separately on one pair of cores.

Over 3 runs of 100 ms, netipx was faster on IPv6 in both tests.
For IPv4, netipx was faster in `BenchmarkAPI` and netipz was faster
in `BenchmarkOps`. Over 7 runs of 300 ms, netipx was faster in all
4 cases.

### Nested jump tables

`BenchmarkNested` places almost every address in one bucket at each
level. A lookup in netipz visits at most 3 jump tables before a binary
search. The generator needs room for at least 2 levels, so it skips
IPv4 at 100,000 and 1M addresses.

Times are in ns per lookup. Memory is in bytes per stored range.

| Input         | netipx ns | netipz ns | netipx bytes | netipz bytes |
| ------------- | --------: | --------: | -----------: | -----------: |
| IPv4, 100     |      39.1 |      19.8 |         51.0 |         33.9 |
| IPv4, 1,000   |      59.9 |       7.9 |         49.4 |         23.9 |
| IPv6, 100     |      40.1 |      25.9 |         51.0 |         57.1 |
| IPv6, 1,000   |      62.8 |      33.6 |         49.4 |         48.5 |
| IPv6, 100,000 |     118.7 |      97.9 |         48.0 |         48.7 |
| IPv6, 1M      |     273.0 |     216.2 |         48.0 |         45.0 |

netipz used more memory per range than netipx on the IPv6 sets of
100 and 100,000 addresses. This input exercises the limit on table
depth. Other inputs may take longer.

## How to repeat the measurements

### Run the local benchmarks

From the netipz checkout, run these commands on Linux. Adjust the
core numbers for your CPU.

```sh
set -e
cd bench
export GOMAXPROCS=2 GOAMD64=v1
go test -c -o /tmp/netipz-bench.test .
run_netipz_benchmark() {
    taskset -c "$1" /tmp/netipz-bench.test -test.run '^$' -test.bench "$2" \
        -test.benchtime=100ms -test.count=3
}
impl='^impl=(netipx|public|bart|bart-frozen)$'
batch='^mix=Uniform$/^hit=0.5$'
ops='^BenchmarkOps$/^fam=V4$/^n=(1000|1000000)$/./^op=(AddSetLoop|AddOneRebuild|Churn100|Union|Intersect|Subtract|ContainsPrefix|OverlapsPrefix|Ranges|Prefixes)$'
ops="$ops"'|^BenchmarkOps$/^fam=V4$/^n=1000$/./^op=Overlaps$'
ops="$ops"'|^BenchmarkOps$/^fam=V6$/^n=(1000|1000000)$/./^op=(Ranges|Prefixes)$'

run_netipz_benchmark 0-1 '^BenchmarkAPI$' &
api_pid=$!
run_netipz_benchmark 2-3 "$ops" &
ops_pid=$!
(
    run_netipz_benchmark 4-5 "^BenchmarkContainsRandom$/./././$impl"
    run_netipz_benchmark 4-5 '^BenchmarkNested$/././^input=nested$'
) &
random_pid=$!
(
    run_netipz_benchmark 6-7 "^BenchmarkContains$/./././$impl/$batch"
    run_netipz_benchmark 6-7 '^BenchmarkLatency$'
    run_netipz_benchmark 6-7 '^BenchmarkSmall$'
    run_netipz_benchmark 8-9 "^BenchmarkContains$/^shape=BGP$/./^n=(1000|1000000)$/$impl/$batch"
) &
batch_pid=$!
status=0
for pid in "$api_pid" "$ops_pid" "$random_pid" "$batch_pid"; do
    wait "$pid" || status=1
done
if [ "$status" != 0 ]; then exit "$status"; fi

run_netipz_benchmark 0-1 '^BenchmarkEmptySet$'
build="^BenchmarkBuild$/^shape=(BGP|Clustered)$/./^n=1000000$/$impl"
run_netipz_benchmark 0-1 "$build|^BenchmarkBuild$/^shape=Clustered$/^fam=V6$/^n=1000$/$impl"
```

To repeat the separate `Ranges` measurements, use the same test binary
and environment. The first command gives the numbers in the table.

```sh
api_ranges='^BenchmarkAPI$/^impl=(netipx|netipz)$/^fam=V[46]$/^n=(10|1000)$/^IPSet[.]Ranges$'
ops_ranges='^BenchmarkOps$/^fam=V[46]$/^n=(1000|1000000)$/^impl=(netipx|public)$/^op=Ranges$'
taskset -c 0-1 /tmp/netipz-bench.test -test.run '^$' \
    -test.bench "$api_ranges|$ops_ranges" -test.count=3 -test.benchtime=100ms -test.benchmem

api_ranges='^BenchmarkAPI$/^impl=(netipx|netipz)$/^fam=V[46]$/^n=1000$/^IPSet[.]Ranges$'
ops_ranges='^BenchmarkOps$/^fam=V[46]$/^n=1000$/^impl=(netipx|public)$/^op=Ranges$'
taskset -c 0-1 /tmp/netipz-bench.test -test.run '^$' \
    -test.bench "$api_ranges|$ops_ranges" -test.count=7 -test.benchtime=300ms -test.benchmem
```

### Run iprbench

In the iprbench checkout at `fdda852`, set `NETIPZ` to the absolute
path of the netipz checkout. Use the same Go version as above.
[`check_routes.go`](check_routes.go) prints the route and range counts
and retained bytes per route. It also compares the aggregated
prefixes and checks the cold probes on the original table. These
commands group runs by package. We rotated the order between runs.

```sh
set -e
export GOAMD64=v1 GOMAXPROCS=1
work=$(mktemp -d)
cp go.mod go.sum "$work/"
export GOFLAGS="-modfile=$work/go.mod"
go mod edit -modfile="$work/go.mod" -replace "github.com/oschwald/netipz=$NETIPZ"
for pass in 1 2 3; do
    taskset -c 2 go run "$NETIPZ/bench/check_routes.go"
done
run_route_benchmark() {
    taskset -c 3 go test -p 1 -cpu=1 -benchmem -run '^$' -bench "$1" \
        -count="$2" -benchtime="$3" ./netipz ./litefrozen
}
original='^BenchmarkContains$/./^data=tier1$'
mixed='^BenchmarkContains$/./^data=tier1-internal$/^n=(1k|10k)$/././^mode=cold$'
run_route_benchmark "$original|$mixed" 5 250ms
run_route_benchmark '^BenchmarkBuild$/./^data=tier1$' 3 3x
run_route_benchmark '^BenchmarkSize$/./^data=tier1$/./^n=1M$' 3 1x
go test -c -o "$work/routes.test" "$NETIPZ/bench/route_ranges_test.go"
taskset -c 3 "$work/routes.test" -test.bench '^BenchmarkRouteMix$' \
    -test.benchmem -test.count=5 -test.benchtime=150ms
taskset -c 3 "$work/routes.test" -test.bench '^BenchmarkRouteRanges$' \
    -test.benchmem -test.count=7 -test.benchtime=500ms
```
