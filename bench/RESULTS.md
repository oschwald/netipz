# Benchmark results

We compared lookup time, build time and memory use across netipz,
netipx, `bart.Lite` and `bart.LiteFrozen` on generated IPv4 and IPv6 ranges.

- netipz had the lowest median lookup time in 21 of 24 batches with a
  50% hit rate and in 12 of 24 tests with fresh random addresses.
- At 1 million requested ranges, netipz built each of the 4 sets in
  the least time per merged range. It used the least memory in 3 of
  those tests. LiteFrozen used less for clustered IPv4 ranges.
- An empty set retained 24 bytes in netipx and 176 in netipz. With 10
  ranges, netipx returned `Ranges` faster for both address families.
  At 1,000 ranges, the faster package varied between runs.

## Test setup

On 2026-12-26 we used Go 1.27.5 on linux/amd64 with `GOAMD64=v1`.
We tested one CPU, an Intel Core Ultra 7 265K. Times and memory figures
are medians. Lower numbers are better.

| Name       | Package and type                                   | Lookup benchmark name |
| ---------- | -------------------------------------------------- | --------------------- |
| netipx     | `go4.org/netipx` at `3075585bcbeb`, `IPSet`        | `impl=netipx`         |
| netipz     | This package's exported `IPSet` and `IPSetBuilder` | `impl=public`         |
| Lite       | `github.com/gaissmai/bart` v0.32.0, mutable `Lite` | `impl=bart`           |
| LiteFrozen | The same version of bart, immutable `LiteFrozen`   | `impl=bart-frozen`    |

For generated inputs, the benchmarks give ranges to the set builders.
For bart, they split each range into prefixes and insert them into
`Lite`. For LiteFrozen they also call `AggregatePersist().Freeze()`.
Build times include these steps. Lookup times exclude them.

## Internet routing table

[iprbench at af8e8f0](https://github.com/gaissmai/iprbench/tree/af8e8f0)
uses a bgp.tools snapshot of 1,342,524 routes, with 1,079,475 IPv4
routes and 263,049 IPv6 routes. We used one performance core and
rotated the order of the benchmarks between runs. Other cores also
ran tests during part of the measurement.

### Lookups

netipz had the lower median lookup time in all 12 cases. The
difference for IPv6 misses with Zipf queries was only 0.08 ns.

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
| IPv4 hit  |        3.48 |            7.16 |        2.77 |            8.10 |        3.47 |            7.41 |
| IPv4 miss |        3.22 |            5.00 |        2.60 |            5.35 |        3.52 |            4.20 |
| IPv6 hit  |       11.21 |           15.64 |       14.23 |           15.02 |       11.62 |           16.08 |
| IPv6 miss |        3.40 |            3.60 |        2.43 |            3.51 |        3.29 |            3.37 |

### Memory and build time per input route

The last two columns give bytes retained per **input route**. We measured
each size 3 times after garbage collection. The sample uses the first
1 million routes in the shuffled snapshot.

| Input routes | Merged ranges | netipz | LiteFrozen |
| -----------: | ------------: | -----: | ---------: |
|    1,000,000 |       238,291 |  3.504 |      3.515 |
|    1,342,524 |       141,576 |  2.164 |      2.368 |

The extra routes fill gaps between ranges. The full table has fewer
merged ranges than the sample. Both libraries used about 3.5 bytes
per input route on the sample. We also measured the full table with
`common.HeapDelta`, using `Lite.Freeze()` for LiteFrozen.

On the full table, a build took 66.39 ns per input route for netipz
and 122.0 ns for LiteFrozen. We ran 3 builds per pass for 3 passes.
Builds of large, unordered IPv4 batches use 8 temporary bytes per
input range for sorting. With `-benchmem`, the full build allocated
124.68 MB in netipz and 67.54 MB in LiteFrozen. These totals include
temporary allocations.

### Adding internal routes

`BenchmarkRouteMix` adds routes to the full snapshot and repeats the
original cold hits for that address family. It also times 1,048,576
hits on the added routes. Each query uses the first address of a
randomly chosen prefix. The two rows without added routes share one
build. The times are medians of 5 runs of 150 ms.

| Routes added                 | Original hits, ns | Internal hits, ns | Build, ns/route | Retained B/route |
| ---------------------------- | ----------------: | ----------------: | --------------: | ---------------: |
| None, IPv4 hits              |              3.37 |                   |           74.87 |            2.164 |
| 1,000 prefixes in 10.0.0.0/8 |              3.18 |              9.34 |           85.67 |            2.177 |
| None, IPv6 hits              |             10.83 |                   |           74.87 |            2.164 |
| 1,000 /64s in fd12:3456::/32 |             10.82 |             10.71 |           89.06 |            2.197 |
| fd00::/8                     |             10.86 |                   |           83.82 |            2.331 |

The IPv4 mix follows [issue #12](https://github.com/oschwald/netipz/issues/12).
It adds 300 hosts, 300 links, 200 smaller subnets and 200 /24s.
The set kept both bitmaps in each test. More widely scattered fine
routes can send enough keys to the exact search that netipz chooses
a jump table for that family instead.

### Exporting ranges

On the full table, `IPSet.Ranges` took 1.83 ms to return 141,576
ranges. It made one allocation of 6,799,360 bytes for the result.
The median covers 7 runs of 500 ms. netipz converts the compact keys
directly into ranges. `Prefixes` and builder operations that read a set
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

| Input                   | netipx | netipz |   Lite | LiteFrozen |
| ----------------------- | -----: | -----: | -----: | ---------: |
| IPv4 Singles, 1,000     |  60.60 |   4.86 |   8.42 |       8.62 |
| IPv4 Singles, 100,000   | 116.50 |   5.74 |  29.72 |      16.46 |
| IPv4 Singles, 1M        | 270.60 |  12.15 |  86.19 |      48.22 |
| IPv4 BGP, 1,000         |  61.24 |   4.58 |   8.44 |       8.63 |
| IPv4 BGP, 100,000       | 118.50 |   5.64 |  22.10 |       7.12 |
| IPv4 BGP, 1M            | 269.20 |   3.22 |  34.50 |       5.79 |
| IPv4 Unaligned, 1,000   |  61.75 |   4.64 |  19.06 |      11.76 |
| IPv4 Unaligned, 100,000 | 118.70 |   5.87 |  57.00 |      17.92 |
| IPv4 Unaligned, 1M      | 289.60 |  13.56 | 113.50 |      27.69 |
| IPv4 Clustered, 1,000   |  58.75 |   8.15 |  15.24 |       6.88 |
| IPv4 Clustered, 100,000 | 114.90 |  10.35 |  21.29 |       8.46 |
| IPv4 Clustered, 1M      | 255.10 |  21.88 |  45.02 |      13.29 |
| IPv6 Singles, 1,000     |  61.79 |   6.83 |   9.08 |       9.67 |
| IPv6 Singles, 100,000   | 119.20 |  11.35 |  24.67 |      13.77 |
| IPv6 Singles, 1M        | 285.60 |  27.99 | 126.90 |      50.29 |
| IPv6 BGP, 1,000         |  59.10 |   6.83 |   9.02 |       9.60 |
| IPv6 BGP, 100,000       | 115.00 |  11.28 |  25.03 |      13.73 |
| IPv6 BGP, 1M            | 283.50 |  28.60 | 121.20 |      42.23 |
| IPv6 Unaligned, 1,000   |  61.61 |   6.56 |  20.64 |      12.31 |
| IPv6 Unaligned, 100,000 | 119.10 |  11.34 | 112.00 |      40.96 |
| IPv6 Unaligned, 1M      | 280.40 |  24.91 | 219.60 |     119.00 |
| IPv6 Clustered, 1,000   |  59.71 |  13.85 |  23.86 |      15.70 |
| IPv6 Clustered, 100,000 | 116.30 |  20.75 |  90.85 |      35.91 |
| IPv6 Clustered, 1M      | 261.90 |  37.05 | 278.80 |     158.90 |

### A new random address on each lookup

`BenchmarkContainsRandom` generates each batch with the timer stopped.
It draws IPv4 addresses from the whole address space and IPv6 addresses
from `2000::/3`. At 1M BGP prefixes, 8.8% of IPv4 queries and 0.09%
of IPv6 queries hit the set.

netipz had the lowest median lookup time in 12 cases, LiteFrozen in 10
and Lite in 2.

| Input                   | netipx | netipz |  Lite | LiteFrozen |
| ----------------------- | -----: | -----: | ----: | ---------: |
| IPv4 Singles, 1,000     |  57.49 |   3.55 |  4.06 |       4.25 |
| IPv4 Singles, 100,000   | 115.40 |   4.90 | 16.58 |      10.45 |
| IPv4 Singles, 1M        | 270.40 |  12.20 | 31.82 |      17.15 |
| IPv4 BGP, 1,000         |  56.94 |   3.39 |  3.93 |       4.12 |
| IPv4 BGP, 100,000       | 115.60 |   4.91 | 16.38 |      10.08 |
| IPv4 BGP, 1M            | 259.90 |   3.27 | 21.12 |       5.83 |
| IPv4 Unaligned, 1,000   |  57.11 |   3.50 |  4.54 |       2.42 |
| IPv4 Unaligned, 100,000 | 115.90 |   5.03 | 25.22 |      11.27 |
| IPv4 Unaligned, 1M      | 283.40 |  13.86 | 50.49 |      21.04 |
| IPv4 Clustered, 1,000   |  41.29 |   2.93 |  5.60 |       2.53 |
| IPv4 Clustered, 100,000 |  86.76 |   3.67 |  6.16 |       3.93 |
| IPv4 Clustered, 1M      | 125.60 |   7.79 | 23.34 |      11.46 |
| IPv6 Singles, 1,000     |  56.21 |   5.40 |  4.72 |       4.95 |
| IPv6 Singles, 100,000   | 114.20 |  10.19 | 11.59 |       5.63 |
| IPv6 Singles, 1M        | 270.00 |  39.27 | 60.13 |      37.81 |
| IPv6 BGP, 1,000         |  55.19 |   5.35 |  4.68 |       4.93 |
| IPv6 BGP, 100,000       | 113.80 |  10.19 | 11.00 |       5.49 |
| IPv6 BGP, 1M            | 276.00 |  44.81 | 61.91 |      39.10 |
| IPv6 Unaligned, 1,000   |  56.05 |   5.29 |  4.85 |       3.24 |
| IPv6 Unaligned, 100,000 | 113.50 |  10.14 | 14.91 |       8.21 |
| IPv6 Unaligned, 1M      | 266.30 |  38.02 | 65.72 |      36.44 |
| IPv6 Clustered, 1,000   |  41.39 |   4.67 |  5.43 |       2.72 |
| IPv6 Clustered, 100,000 |  84.48 |   4.35 | 14.01 |       9.70 |
| IPv6 Clustered, 1M      | 118.20 |   7.96 | 24.51 |       8.24 |

At 100,000 IPv6 BGP prefixes, a random lookup took 5.49 ns with
LiteFrozen and 10.19 ns with netipz. With half hits on the same set,
netipz took 11.28 ns and LiteFrozen took 13.73 ns.

### One lookup at a time

`BenchmarkLatency` uses the BGP input and the same mix of hits and misses
as the first batch. Each result determines the index of the next query,
so the CPU cannot overlap lookups.

| Input         | netipx | netipz |   Lite | LiteFrozen |
| ------------- | -----: | -----: | -----: | ---------: |
| IPv4, 1,000   |  62.30 |   8.99 |  16.04 |      16.62 |
| IPv4, 100,000 | 119.00 |  15.71 |  26.93 |      20.51 |
| IPv4, 1M      | 268.20 |  14.14 |  33.47 |      22.40 |
| IPv6, 1,000   |  60.55 |  11.76 |  16.04 |      17.16 |
| IPv6, 100,000 | 117.10 |  25.55 |  51.02 |      30.93 |
| IPv6, 1M      | 275.20 |  84.57 | 237.10 |     150.80 |

On the 1M IPv4 set, a lookup in netipz took 14.14 ns in this test
and 3.22 ns in the batch. On the 1M IPv6 set the times were
84.57 ns and 28.60 ns.

### Small sets

`BenchmarkSmall` uses BGP prefixes and batches with half hits.
Lite had the lowest median for 4 IPv6 prefixes. netipz had the lowest
median for the other 9 inputs.

| Input     | netipx | netipz | Lite | LiteFrozen |
| --------- | -----: | -----: | ---: | ---------: |
| IPv4, 1   |   9.72 |   2.34 | 5.26 |       5.52 |
| IPv4, 4   |  17.67 |   3.87 | 5.24 |       5.55 |
| IPv4, 16  |  27.12 |   2.83 | 6.25 |       6.58 |
| IPv4, 64  |  36.65 |   3.15 | 6.31 |       6.67 |
| IPv4, 256 |  46.61 |   3.07 | 9.22 |       9.52 |
| IPv6, 1   |  10.41 |   3.70 | 5.40 |       5.82 |
| IPv6, 4   |  17.47 |   7.14 | 5.27 |       5.72 |
| IPv6, 16  |  25.48 |   6.65 | 9.18 |       9.81 |
| IPv6, 64  |  35.00 |   5.76 | 8.64 |       9.39 |
| IPv6, 256 |  45.48 |   4.86 | 7.99 |       8.84 |

### Efficiency cores

We repeated the BGP batch with half hits on 2 efficiency cores of the
same CPU.

| Input           | netipx | netipz |   Lite | LiteFrozen |
| --------------- | -----: | -----: | -----: | ---------: |
| IPv4 BGP, 1,000 |  87.71 |   6.62 |  17.59 |      16.13 |
| IPv4 BGP, 1M    | 332.80 |   3.86 | 130.30 |      23.67 |
| IPv6 BGP, 1,000 |  81.21 |   9.86 |  16.61 |      15.46 |
| IPv6 BGP, 1M    | 333.10 |  42.84 | 262.50 |     246.60 |

### Memory and build time per merged range

`BenchmarkBuild` divides time and memory by the number of **merged
ranges**. The 1M IPv4 BGP input produces 970,839 prefixes that merge
into 897,548 ranges. The 1M IPv6 Clustered input produces 1,000,000
ranges that take 2,265,153 prefixes to cover. The Internet routing
table uses bytes per input route.

The first table gives retained heap bytes per merged range after
garbage collection. It includes the lookup function and the finished
set. It excludes temporary allocations during the build.

| Input                 | netipx | netipz |  Lite | LiteFrozen |
| --------------------- | -----: | -----: | ----: | ---------: |
| IPv4 BGP, 1M          |   48.0 |    4.9 |  32.2 |        6.5 |
| IPv6 BGP, 1M          |   48.0 |   36.2 |  75.5 |       40.0 |
| IPv4 Clustered, 1M    |   48.0 |   18.6 |  57.4 |       17.1 |
| IPv6 Clustered, 1,000 |   49.2 |   45.8 | 235.7 |      380.7 |
| IPv6 Clustered, 1M    |   48.0 |   40.6 | 233.6 |      117.8 |

The second table gives build time in ns per merged range.

| Input                 | netipx | netipz |  Lite | LiteFrozen |
| --------------------- | -----: | -----: | ----: | ---------: |
| IPv4 BGP, 1M          |  373.1 |   43.6 | 189.2 |      225.4 |
| IPv6 BGP, 1M          |  329.1 |  185.1 | 220.7 |      429.1 |
| IPv4 Clustered, 1M    |  402.2 |   47.6 | 349.6 |      495.1 |
| IPv6 Clustered, 1,000 |  141.1 |   89.1 | 281.1 |      750.5 |
| IPv6 Clustered, 1M    |  366.0 |  183.0 | 604.2 |    1,544.0 |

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
| Add 1,000 small sets and build, total               | 1,000 |      2.67 ms |  0.844 ms |
| Add 1,000 small sets and build, total               |    1M |    415.10 ms |  11.79 ms |
| Add one address and rebuild, total                  | 1,000 |     0.028 ms |  0.009 ms |
| Add one address and rebuild, total                  |    1M |     52.74 ms |   8.78 ms |
| Alternate 50 adds and 50 removes, then build, total |    1M |  2,666.00 ms | 518.00 ms |
| Union, per range                                    |    1M |    599.30 ns |  33.19 ns |
| Intersection, per range                             |    1M |    408.50 ns |  28.21 ns |
| Subtraction, per range                              |    1M |    238.60 ns |  35.11 ns |
| `Overlaps` on disjoint sets, per range              | 1,000 | 11,366.00 ns |  17.23 ns |
| `ContainsPrefix`, per query                         |    1M |      4.12 ms |   6.15 ns |
| `OverlapsPrefix`, per query                         |    1M |      7.67 ms |   5.24 ns |
| `Ranges`, IPv4, per range                           | 1,000 |      8.27 ns |   8.60 ns |
| `Ranges`, IPv4, per range                           |    1M |     18.27 ns |   8.09 ns |
| `Ranges`, IPv6, per range                           | 1,000 |     10.79 ns |   9.52 ns |
| `Ranges`, IPv6, per range                           |    1M |     13.32 ns |   9.56 ns |
| `Prefixes`, IPv4, per range                         |    1M |     59.66 ns |  25.14 ns |
| `Prefixes`, IPv6, per range                         |    1M |     58.09 ns |  23.38 ns |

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
| `AddrNext`, IPv6               |    13.37 |   1.56 |
| `AddrPrior`, IPv6              |    13.36 |   1.36 |
| `RangeOfPrefix`, IPv4          |    17.09 |   4.99 |
| `PrefixLastIP`, IPv4           |     7.01 |   2.44 |
| `IPRange.Prefix`, IPv4         |    19.85 |   6.46 |
| `IPRange.AppendPrefixes`, IPv4 |   401.90 | 155.90 |
| `IPRange.String`, IPv4         |   119.20 |  24.05 |
| `IPRange.IsValid`, IPv4        |     4.29 |   3.30 |
| `ParseIPRange`, IPv4           |    24.83 |  26.16 |
| `ParseIPRange`, IPv6           |    68.23 |  69.22 |
| `IPSet.ContainsRange`, IPv4    | 3,663.00 |  10.20 |
| `IPSet.ContainsRange`, IPv6    |   263.70 |  10.26 |

### Exporting 1,000 generated ranges

`BenchmarkAPI` and `BenchmarkOps` use the same BGP ranges and seed.
The first reports time per call and the second reports time per
stored range. When the benchmarks ran concurrently, netipz had the
lower median time per call for IPv4 and netipx for IPv6. The
[`BenchmarkOps` table](#builder-and-set-operations) shows the reverse.

We repeated just these tests on the same pair of cores for 7 runs
of 300 ms each. Both benchmarks then favored netipz for IPv4 and
netipx for IPv6. The change in the `BenchmarkOps` results shows how
sensitive this comparison is to the test conditions.

### Nested jump tables

`BenchmarkNested` places almost every address in one bucket at each
level. A lookup in netipz visits at most 3 jump tables before a binary
search. The generator needs room for at least 2 levels, so it skips
IPv4 at 100,000 and 1M addresses.

Times are in ns per lookup. Memory is in bytes per stored range.

| Input         | netipx ns | netipz ns | netipx bytes | netipz bytes |
| ------------- | --------: | --------: | -----------: | -----------: |
| IPv4, 100     |      38.7 |      19.8 |         51.0 |         33.9 |
| IPv4, 1,000   |      60.5 |       7.9 |         49.4 |         23.9 |
| IPv6, 100     |      39.0 |      25.8 |         51.0 |         57.1 |
| IPv6, 1,000   |      61.6 |      33.5 |         49.4 |         48.5 |
| IPv6, 100,000 |     118.3 |     100.8 |         48.0 |         48.7 |
| IPv6, 1M      |     308.0 |     231.3 |         48.0 |         45.0 |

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

To repeat the separate `Ranges` comparison, use the same test binary
and environment after the other benchmarks finish.

```sh
api_ranges='^BenchmarkAPI$/^impl=(netipx|netipz)$/^fam=V[46]$/^n=1000$/^IPSet[.]Ranges$'
ops_ranges='^BenchmarkOps$/^fam=V[46]$/^n=1000$/^impl=(netipx|public)$/^op=Ranges$'
taskset -c 4-5 /tmp/netipz-bench.test -test.run '^$' \
    -test.bench "$api_ranges|$ops_ranges" -test.count=7 -test.benchtime=300ms -test.benchmem
```

### Run iprbench

In the iprbench checkout at `af8e8f0`, set `NETIPZ` to the absolute
path of the netipz checkout. Use the same Go version as above.
[`check_routes.go`](check_routes.go) prints the route and range counts
and retained bytes per route. It also compares the aggregated
prefixes and checks every cold probe.

```sh
set -e
export GOAMD64=v1 GOMAXPROCS=1
go mod edit -replace "github.com/oschwald/netipz=$NETIPZ"
for pass in 1 2 3; do
    taskset -c 6 go run "$NETIPZ/bench/check_routes.go"
done
run_route_benchmark() {
    taskset -c 6 go test -p 1 -cpu=1 -benchmem -run '^$' -bench "$1" \
        -count="$2" -benchtime="$3" ./netipz ./litefrozen
}
run_route_benchmark '^BenchmarkContains$/./^data=tier1$' 5 250ms
run_route_benchmark '^BenchmarkBuild$/./^data=tier1$' 3 3x
run_route_benchmark '^BenchmarkSize$/./^data=tier1$/./^n=1M$' 3 1x
taskset -c 4 go test -cpu=1 -bench '^BenchmarkRouteMix$' -benchmem \
    -count=5 -benchtime=150ms "$NETIPZ/bench/route_ranges_test.go"
taskset -c 6 go test -cpu=1 -bench '^BenchmarkRouteRanges$' -benchmem \
    -count=7 -benchtime=500ms "$NETIPZ/bench/route_ranges_test.go"
```
