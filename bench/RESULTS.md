# Benchmark results

We compared lookup time, build time and memory use across netipz,
netipx, `bart.Lite` and `bart.LiteFrozen` on generated IPv4 and IPv6 ranges.

- netipz had the lowest median lookup time in 21 of 24 batches with a
  50% hit rate and in 13 of 24 tests with fresh random addresses.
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
| Lite (mutable) | `github.com/gaissmai/bart` v0.32.2, `Lite`         | `impl=bart`           |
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
LiteFrozen had a lower median on Zipf IPv6 misses. The difference
was within the variation between runs.

This table favors both netipz bitmaps. All IPv4 range boundaries
fall on /24s and all IPv6 boundaries fall on /48s. The IPv4 bitmap
checks one bit per /24. The IPv6 index can answer a lookup at /16,
then checks smaller blocks only as needed. On a mixed table that
still qualifies for a bitmap, only the IPv4 /16s or IPv6 /32s with
finer boundaries need exact searches.

Each time is in ns per `Contains` call from 6 runs of 250 ms.
Zipf gives popular addresses more queries than other addresses.
In cold mode, iprbench cycles through 1,048,576 addresses per case in
random order. Both sets returned the expected answer for all 4,194,304
cold probes. The prefixes from netipz matched the aggregated prefixes
from bart.

| Lookup    | Cold netipz | Cold LiteFrozen | Warm netipz | Warm LiteFrozen | Zipf netipz | Zipf LiteFrozen |
| --------- | ----------: | --------------: | ----------: | --------------: | ----------: | --------------: |
| IPv4 hit  |        3.33 |            4.19 |        2.77 |            4.66 |        3.36 |            4.02 |
| IPv4 miss |        3.28 |            4.10 |        2.59 |            4.58 |        3.41 |            4.02 |
| IPv6 hit  |       11.22 |           15.49 |       11.72 |           15.09 |       11.70 |           15.95 |
| IPv6 miss |        3.29 |            3.51 |        2.41 |            3.50 |        3.40 |            3.31 |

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

On the full table, a build took 68.15 ns per input route for netipz
and 128.10 ns for LiteFrozen. We ran 3 builds per pass for 6 passes.
Builds of large, unordered IPv4 batches use 8 temporary bytes per
input range for sorting. With `-benchmem`, the full build allocated
124.67 MB in netipz and 67.54 MB in LiteFrozen. These totals include
temporary allocations.

### Adding internal routes

The `tier1-internal` benchmark in iprbench adds 1,000 or 10,000 routes
**per family** to the full table. It puts IPv4 routes in 10.0.0.0/8
and IPv6 routes in one unique local /48. The times are in ns per
cold `Contains` call over 6 runs of 250 ms. Public hits match the
original routes. Internal hits match the added routes.

| Added per family | Lookup | Public netipz | Public LiteFrozen | Internal netipz | Internal LiteFrozen | Miss netipz | Miss LiteFrozen |
| ---------------: | ------ | ------------: | ----------------: | --------------: | ------------------: | ----------: | --------------: |
|            1,000 | IPv4   |          3.34 |              4.29 |            9.27 |                8.01 |        3.44 |            4.12 |
|            1,000 | IPv6   |         11.20 |             15.51 |           11.07 |               14.52 |        3.34 |            3.46 |
|           10,000 | IPv4   |          3.31 |              4.23 |            6.19 |                9.32 |        3.43 |            4.20 |
|           10,000 | IPv6   |         11.21 |             15.47 |           10.44 |               15.74 |        3.38 |            3.55 |

On both mixed tables, netipz had lower median times for public hits
than LiteFrozen. LiteFrozen was faster for internal IPv4 hits with
1,000 routes added per family. At 10,000, netipz was faster for
internal hits in both families.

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

We ran each test 3 times with `-benchtime=100ms` and `GOMAXPROCS=2`.
We ran the batch, random and dependent lookup benchmarks one at a
time on pairs of performance cores. When these benchmarks ran
concurrently, the times varied more on large sets. The small-set
and build benchmarks overlapped with iprbench on other cores.
The efficiency test used 2 efficiency cores.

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
| IPv4 Singles, 1,000     |  59.74 |   4.77 |           8.43 |       8.80 |
| IPv4 Singles, 100,000   | 114.50 |   5.53 |          29.83 |      16.15 |
| IPv4 Singles, 1M        | 272.80 |  12.27 |          71.41 |      28.14 |
| IPv4 BGP, 1,000         |  59.74 |   4.48 |           8.39 |       8.76 |
| IPv4 BGP, 100,000       | 114.90 |   5.49 |          21.61 |       6.64 |
| IPv4 BGP, 1M            | 250.60 |   3.27 |          26.77 |       5.81 |
| IPv4 Unaligned, 1,000   |  60.29 |   4.46 |          18.99 |       9.80 |
| IPv4 Unaligned, 100,000 | 116.50 |   5.88 |          50.19 |      17.20 |
| IPv4 Unaligned, 1M      | 264.60 |  12.40 |          91.55 |      25.81 |
| IPv4 Clustered, 1,000   |  57.66 |   8.15 |          14.84 |       6.74 |
| IPv4 Clustered, 100,000 | 111.90 |   9.99 |          20.83 |       8.49 |
| IPv4 Clustered, 1M      | 236.60 |  20.66 |          41.88 |      13.30 |
| IPv6 Singles, 1,000     |  61.03 |   6.75 |           8.93 |       9.44 |
| IPv6 Singles, 100,000   | 116.10 |  11.23 |          24.73 |      13.42 |
| IPv6 Singles, 1M        | 262.00 |  23.73 |          80.83 |      36.72 |
| IPv6 BGP, 1,000         |  57.45 |   6.69 |           8.86 |       9.39 |
| IPv6 BGP, 100,000       | 111.80 |  11.25 |          24.61 |      13.32 |
| IPv6 BGP, 1M            | 261.60 |  23.32 |          70.60 |      34.02 |
| IPv6 Unaligned, 1,000   |  59.96 |   6.54 |          20.30 |      12.10 |
| IPv6 Unaligned, 100,000 | 114.50 |  11.19 |          92.46 |      34.68 |
| IPv6 Unaligned, 1M      | 266.50 |  23.91 |         205.10 |     105.30 |
| IPv6 Clustered, 1,000   |  58.51 |  13.66 |          23.67 |      15.41 |
| IPv6 Clustered, 100,000 | 112.70 |  20.30 |          75.57 |      34.38 |
| IPv6 Clustered, 1M      | 243.90 |  34.24 |         246.60 |     115.30 |

### A new random address on each lookup

`BenchmarkContainsRandom` generates each batch with the timer stopped.
It draws IPv4 addresses from the whole address space and IPv6 addresses
from `2000::/3`. At 1M BGP prefixes, 8.8% of IPv4 queries and 0.09%
of IPv6 queries hit the set.

netipz had the lowest median lookup time in 13 cases, LiteFrozen in 9
and Lite in 2.

| Input                   | netipx | netipz | Lite (mutable) | LiteFrozen |
| ----------------------- | -----: | -----: | -------------: | ---------: |
| IPv4 Singles, 1,000     |  56.29 |   3.51 |           3.97 |       4.30 |
| IPv4 Singles, 100,000   | 112.40 |   4.81 |          15.65 |       7.77 |
| IPv4 Singles, 1M        | 248.20 |  10.81 |          27.05 |      14.32 |
| IPv4 BGP, 1,000         |  56.27 |   3.36 |           3.86 |       4.17 |
| IPv4 BGP, 100,000       | 111.70 |   4.81 |          15.29 |       7.23 |
| IPv4 BGP, 1M            | 236.50 |   3.23 |          18.75 |       5.63 |
| IPv4 Unaligned, 1,000   |  55.79 |   3.56 |           4.44 |       3.10 |
| IPv4 Unaligned, 100,000 | 113.50 |   4.97 |          23.99 |       7.79 |
| IPv4 Unaligned, 1M      | 256.40 |  11.36 |          53.32 |      18.86 |
| IPv4 Clustered, 1,000   |  40.45 |   2.91 |           5.48 |       3.24 |
| IPv4 Clustered, 100,000 |  84.93 |   3.62 |           6.04 |       4.30 |
| IPv4 Clustered, 1M      | 121.70 |   7.65 |          20.67 |       8.76 |
| IPv6 Singles, 1,000     |  55.04 |   5.32 |           4.67 |       4.85 |
| IPv6 Singles, 100,000   | 110.40 |  10.04 |           8.99 |       4.89 |
| IPv6 Singles, 1M        | 246.20 |  32.69 |          49.12 |      32.46 |
| IPv6 BGP, 1,000         |  53.67 |   5.31 |           4.68 |       4.88 |
| IPv6 BGP, 100,000       | 109.60 |  10.07 |           9.10 |       4.91 |
| IPv6 BGP, 1M            | 247.10 |  32.59 |          49.82 |      28.09 |
| IPv6 Unaligned, 1,000   |  55.05 |   5.27 |           4.82 |       3.19 |
| IPv6 Unaligned, 100,000 | 111.30 |  10.14 |          12.81 |       6.45 |
| IPv6 Unaligned, 1M      | 245.70 |  31.34 |          61.25 |      31.66 |
| IPv6 Clustered, 1,000   |  40.03 |   4.57 |           5.37 |       2.69 |
| IPv6 Clustered, 100,000 |  82.32 |   4.33 |          13.86 |       9.51 |
| IPv6 Clustered, 1M      | 114.40 |   7.37 |          16.41 |       6.33 |

At 100,000 IPv6 BGP prefixes, a random lookup took 4.91 ns with
LiteFrozen and 10.07 ns with netipz. With half hits on the same set,
netipz took 11.25 ns and LiteFrozen took 13.32 ns.

### One lookup at a time

`BenchmarkLatency` uses the BGP input and the same mix of hits and misses
as the first batch. Each result determines the index of the next query,
so the CPU cannot overlap lookups.

| Input         | netipx | netipz | Lite (mutable) | LiteFrozen |
| ------------- | -----: | -----: | -------------: | ---------: |
| IPv4, 1,000   |  61.52 |   8.82 |          15.97 |      16.53 |
| IPv4, 100,000 | 117.20 |  15.46 |          26.53 |      20.03 |
| IPv4, 1M      | 252.80 |  13.88 |          30.63 |      22.34 |
| IPv6, 1,000   |  59.72 |  11.51 |          15.94 |      17.03 |
| IPv6, 100,000 | 113.90 |  25.58 |          49.76 |      31.62 |
| IPv6, 1M      | 268.70 |  58.97 |         146.00 |      86.91 |

On the 1M IPv4 set, a lookup in netipz took 13.88 ns in this test
and 3.27 ns in the batch. On the 1M IPv6 set the times were
58.97 ns and 23.32 ns.

### Small sets

`BenchmarkSmall` uses BGP prefixes and batches with half hits.
Lite had the lowest median for 4 IPv6 prefixes. netipz had the lowest
median for the other 9 inputs.

| Input     | netipx | netipz | Lite (mutable) | LiteFrozen |
| --------- | -----: | -----: | -------------: | ---------: |
| IPv4, 1   |   9.44 |   2.33 |           5.33 |       5.72 |
| IPv4, 4   |  17.43 |   3.85 |           5.31 |       5.70 |
| IPv4, 16  |  27.05 |   2.83 |           6.33 |       6.69 |
| IPv4, 64  |  36.45 |   3.15 |           6.36 |       6.74 |
| IPv4, 256 |  47.19 |   3.06 |           9.35 |       9.91 |
| IPv6, 1   |  10.28 |   3.69 |           5.51 |       5.85 |
| IPv6, 4   |  17.73 |   7.14 |           5.38 |       5.76 |
| IPv6, 16  |  25.67 |   6.70 |           9.23 |       9.73 |
| IPv6, 64  |  35.00 |   5.77 |           8.56 |       9.17 |
| IPv6, 256 |  45.57 |   4.83 |           7.95 |       8.61 |

### Efficiency cores

We repeated the BGP batch with half hits on 2 efficiency cores of the
same CPU.

| Input           | netipx | netipz | Lite (mutable) | LiteFrozen |
| --------------- | -----: | -----: | -------------: | ---------: |
| IPv4 BGP, 1,000 |  87.08 |   6.61 |          17.59 |      16.15 |
| IPv4 BGP, 1M    | 312.20 |   3.81 |          62.36 |      23.42 |
| IPv6 BGP, 1,000 |  81.13 |   9.86 |          16.83 |      15.57 |
| IPv6 BGP, 1M    | 294.80 |  23.78 |         133.90 |      82.92 |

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
| IPv4 BGP, 1M          |  364.8 |   40.5 |          172.3 |      171.1 |
| IPv6 BGP, 1M          |  367.2 |  172.8 |          201.5 |      318.8 |
| IPv4 Clustered, 1M    |  383.2 |   46.0 |          315.8 |      407.8 |
| IPv6 Clustered, 1,000 |  135.9 |   85.3 |          261.8 |      477.0 |
| IPv6 Clustered, 1M    |  394.5 |  184.8 |          592.9 |    1,285.0 |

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
status=0
for pid in "$api_pid" "$ops_pid"; do
    wait "$pid" || status=1
done
if [ "$status" != 0 ]; then exit "$status"; fi

run_netipz_benchmark 4-5 "^BenchmarkContainsRandom$/./././$impl"
run_netipz_benchmark 6-7 "^BenchmarkContains$/./././$impl/$batch"
run_netipz_benchmark 6-7 '^BenchmarkLatency$'
run_netipz_benchmark 6-7 '^BenchmarkSmall$'
run_netipz_benchmark 8-9 "^BenchmarkContains$/^shape=BGP$/./^n=(1000|1000000)$/$impl/$batch"
run_netipz_benchmark 4-5 '^BenchmarkNested$/././^input=nested$'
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
The temporary module file selects bart v0.32.2 for this comparison.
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
go get github.com/gaissmai/bart@v0.32.2
for pass in 1 2 3; do
    taskset -c 2 go run "$NETIPZ/bench/check_routes.go"
done
run_route_benchmark() {
    taskset -c 3 go test -p 1 -cpu=1 -benchmem -run '^$' -bench "$1" \
        -count="$2" -benchtime="$3" ./netipz ./litefrozen
}
run_route_benchmark '^BenchmarkContains$/./^data=(tier1|tier1-internal)$' 6 250ms
run_route_benchmark '^BenchmarkBuild$/./^data=tier1$' 6 3x
run_route_benchmark '^BenchmarkSize$/./^data=tier1$/./^n=1M$' 3 1x
go test -c -o "$work/routes.test" "$NETIPZ/bench/route_ranges_test.go"
taskset -c 3 "$work/routes.test" -test.bench '^BenchmarkRouteMix$' \
    -test.benchmem -test.count=5 -test.benchtime=150ms
taskset -c 3 "$work/routes.test" -test.bench '^BenchmarkRouteRanges$' \
    -test.benchmem -test.count=7 -test.benchtime=500ms
```
