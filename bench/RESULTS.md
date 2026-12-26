# Benchmark results

We compared lookup time, build time and memory use across netipz,
netipx, `bart.Lite` and `bart.LiteFrozen` on generated IPv4 and IPv6 ranges.

- netipz had the lowest median lookup time in 21 of 24 batches with a
  50% hit rate and in 12 of 24 tests with fresh random addresses.
- At 1 million requested ranges, netipz built each of the 4 sets in
  the least time per merged range. It used the least memory in 3 of
  those tests. LiteFrozen used less for clustered IPv4 ranges.
- An empty set retained 24 bytes in netipx and 176 in netipz. In the
  API tests on sets of 10 and 1,000 ranges, `Ranges` took less time
  in netipx.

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

netipz had the lower median lookup time for all hits and IPv4 misses.
LiteFrozen took less time for cold IPv6 misses. The Zipf IPv6 miss
times differed by 0.02 ns.

This table favors both netipz bitmaps. All IPv4 range boundaries
fall on /24s and all IPv6 boundaries fall on /48s. The IPv4 bitmap
checks one bit per /24. The IPv6 index can answer a lookup at /16,
then checks smaller blocks only as needed. A few finer boundaries
require exact searches only in the affected IPv4 /16s or IPv6 /32s.

Each time is in ns per `Contains` call from 5 runs of 250 ms.
Zipf gives popular addresses more queries than other addresses.
In cold mode, iprbench cycles through 1,048,576 addresses per case in
random order. Both sets returned the expected answer for all 4,194,304
cold probes. The prefixes from netipz matched the aggregated prefixes
from bart.

| Lookup    | Cold netipz | Cold LiteFrozen | Warm netipz | Warm LiteFrozen | Zipf netipz | Zipf LiteFrozen |
| --------- | ----------: | --------------: | ----------: | --------------: | ----------: | --------------: |
| IPv4 hit  |        3.30 |            7.08 |        2.75 |            7.96 |        3.15 |            7.32 |
| IPv4 miss |        3.15 |            4.81 |        2.56 |            5.31 |        3.19 |            3.99 |
| IPv6 hit  |       11.18 |           15.52 |       14.37 |           14.86 |       11.66 |           15.86 |
| IPv6 miss |        3.26 |            3.05 |        2.39 |            3.43 |        3.16 |            3.14 |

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

On the full table, a build took 65.31 ns per input route for netipz
and 126.6 ns for LiteFrozen. We ran 3 builds per pass for 3 passes.
Builds of large, unordered IPv4 batches use 8 temporary bytes per
input range for sorting. With `-benchmem`, the full build allocated
124.68 MB in netipz and 67.54 MB in LiteFrozen. These totals include
temporary allocations.

### Exporting ranges

On the full table, `IPSet.Ranges` took 1.84 ms to return 141,576
ranges. It made one allocation of 6,799,360 bytes for the result.
The median covers 7 runs of 500 ms. netipz converts the compact keys
directly into ranges. `Prefixes`, `Overlaps` and builder operations
that read a set can still allocate temporary boundary arrays.

## Generated ranges

We ran each generated test 3 times with `-benchtime=100ms` and
`GOMAXPROCS=2`. Four groups ran concurrently on separate pairs of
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
| IPv4 Singles, 1,000     |  60.76 |   4.81 |   8.37 |       8.61 |
| IPv4 Singles, 100,000   | 117.20 |   5.62 |  29.24 |      16.39 |
| IPv4 Singles, 1M        | 273.50 |  12.28 |  93.42 |      34.19 |
| IPv4 BGP, 1,000         |  61.29 |   4.41 |   8.45 |       8.65 |
| IPv4 BGP, 100,000       | 118.50 |   5.52 |  22.15 |       7.13 |
| IPv4 BGP, 1M            | 272.80 |   3.21 |  32.85 |       5.91 |
| IPv4 Unaligned, 1,000   |  61.60 |   4.45 |  19.18 |      11.78 |
| IPv4 Unaligned, 100,000 | 119.30 |   5.76 |  57.43 |      18.05 |
| IPv4 Unaligned, 1M      | 290.90 |  13.39 | 115.10 |      28.88 |
| IPv4 Clustered, 1,000   |  59.04 |   8.17 |  15.32 |       6.90 |
| IPv4 Clustered, 100,000 | 114.60 |  10.45 |  21.33 |       8.55 |
| IPv4 Clustered, 1M      | 248.70 |  22.56 |  42.23 |      13.20 |
| IPv6 Singles, 1,000     |  62.07 |   6.83 |   9.13 |       9.65 |
| IPv6 Singles, 100,000   | 119.40 |  11.41 |  24.58 |      13.65 |
| IPv6 Singles, 1M        | 285.70 |  28.98 | 126.40 |      53.70 |
| IPv6 BGP, 1,000         |  59.09 |   6.82 |   9.03 |       9.57 |
| IPv6 BGP, 100,000       | 114.80 |  11.43 |  24.71 |      13.71 |
| IPv6 BGP, 1M            | 281.50 |  29.81 | 103.00 |      44.51 |
| IPv6 Unaligned, 1,000   |  61.54 |   6.58 |  20.70 |      12.32 |
| IPv6 Unaligned, 100,000 | 118.60 |  11.15 | 123.40 |      37.69 |
| IPv6 Unaligned, 1M      | 294.50 |  28.91 | 216.50 |     123.60 |
| IPv6 Clustered, 1,000   |  59.86 |  13.87 |  24.05 |      15.77 |
| IPv6 Clustered, 100,000 | 116.70 |  20.86 |  78.63 |      36.62 |
| IPv6 Clustered, 1M      | 257.40 |  38.21 | 267.00 |     160.20 |

### A new random address on each lookup

`BenchmarkContainsRandom` generates each batch with the timer stopped.
It draws IPv4 addresses from the whole address space and IPv6 addresses
from `2000::/3`. At 1M BGP prefixes, 8.8% of IPv4 queries and 0.09%
of IPv6 queries hit the set.

netipz had the lowest median lookup time in 12 cases, LiteFrozen in 10
and Lite in 2.

| Input                   | netipx | netipz |  Lite | LiteFrozen |
| ----------------------- | -----: | -----: | ----: | ---------: |
| IPv4 Singles, 1,000     |  57.50 |   3.51 |  4.08 |       4.24 |
| IPv4 Singles, 100,000   | 115.80 |   4.86 | 16.98 |      10.52 |
| IPv4 Singles, 1M        | 262.60 |  12.31 | 33.46 |      16.60 |
| IPv4 BGP, 1,000         |  57.56 |   3.36 |  3.97 |       4.13 |
| IPv4 BGP, 100,000       | 115.00 |   4.91 | 16.76 |      10.12 |
| IPv4 BGP, 1M            | 258.40 |   3.27 | 21.63 |       5.74 |
| IPv4 Unaligned, 1,000   |  57.21 |   3.43 |  4.54 |       2.44 |
| IPv4 Unaligned, 100,000 | 116.30 |   4.96 | 23.04 |      10.98 |
| IPv4 Unaligned, 1M      | 288.10 |  12.91 | 52.22 |      22.25 |
| IPv4 Clustered, 1,000   |  41.71 |   2.93 |  5.63 |       2.53 |
| IPv4 Clustered, 100,000 |  87.16 |   3.70 |  6.15 |       3.88 |
| IPv4 Clustered, 1M      | 125.60 |   7.65 | 22.35 |      11.47 |
| IPv6 Singles, 1,000     |  56.54 |   5.41 |  4.72 |       4.95 |
| IPv6 Singles, 100,000   | 112.60 |  10.16 | 10.23 |       5.88 |
| IPv6 Singles, 1M        | 268.20 |  40.15 | 60.56 |      41.91 |
| IPv6 BGP, 1,000         |  56.38 |   5.35 |  4.69 |       4.92 |
| IPv6 BGP, 100,000       | 113.40 |  10.20 | 10.75 |       5.50 |
| IPv6 BGP, 1M            | 275.40 |  41.81 | 61.58 |      38.26 |
| IPv6 Unaligned, 1,000   |  57.00 |   5.35 |  4.89 |       3.27 |
| IPv6 Unaligned, 100,000 | 114.10 |  10.15 | 15.61 |       8.88 |
| IPv6 Unaligned, 1M      | 268.00 |  38.84 | 66.74 |      38.61 |
| IPv6 Clustered, 1,000   |  41.66 |   4.66 |  5.43 |       2.73 |
| IPv6 Clustered, 100,000 |  84.58 |   4.46 | 14.00 |       9.68 |
| IPv6 Clustered, 1M      | 118.40 |   7.93 | 20.74 |       7.05 |

At 100,000 IPv6 BGP prefixes, a random lookup took 5.50 ns with
LiteFrozen and 10.20 ns with netipz. With half hits on the same set,
netipz took 11.43 ns and LiteFrozen took 13.71 ns.

### One lookup at a time

`BenchmarkLatency` uses the BGP input and the same mix of hits and misses
as the first batch. Each result determines the index of the next query,
so the CPU cannot overlap lookups.

| Input         | netipx | netipz |   Lite | LiteFrozen |
| ------------- | -----: | -----: | -----: | ---------: |
| IPv4, 1,000   |  62.64 |   8.95 |  16.05 |      16.61 |
| IPv4, 100,000 | 119.50 |  15.49 |  27.08 |      20.68 |
| IPv4, 1M      | 257.40 |  14.24 |  31.34 |      22.38 |
| IPv6, 1,000   |  60.45 |  11.68 |  16.15 |      17.23 |
| IPv6, 100,000 | 116.80 |  26.02 |  50.55 |      31.47 |
| IPv6, 1M      | 272.80 | 124.10 | 214.90 |     152.40 |

On the 1M IPv4 set, a lookup in netipz took 14.24 ns in this test
and 3.21 ns in the batch. On the 1M IPv6 set the times were
124.10 ns and 29.81 ns.

### Small sets

`BenchmarkSmall` uses BGP prefixes and batches with half hits.
Lite had the lowest median for 4 IPv6 prefixes. netipz had the lowest
median for the other 9 inputs.

| Input     | netipx | netipz | Lite | LiteFrozen |
| --------- | -----: | -----: | ---: | ---------: |
| IPv4, 1   |   9.76 |   2.35 | 5.27 |       5.59 |
| IPv4, 4   |  17.59 |   3.84 | 5.30 |       5.53 |
| IPv4, 16  |  27.11 |   2.82 | 6.23 |       6.58 |
| IPv4, 64  |  36.44 |   3.14 | 6.27 |       6.62 |
| IPv4, 256 |  46.70 |   3.06 | 9.18 |       9.57 |
| IPv6, 1   |  10.42 |   3.71 | 5.40 |       5.89 |
| IPv6, 4   |  17.55 |   7.11 | 5.34 |       5.77 |
| IPv6, 16  |  25.70 |   6.68 | 9.21 |       9.85 |
| IPv6, 64  |  35.49 |   5.76 | 8.72 |       9.44 |
| IPv6, 256 |  45.72 |   4.83 | 7.96 |       8.86 |

### Efficiency cores

We repeated the BGP batch with half hits on 2 efficiency cores of the
same CPU.

| Input           | netipx | netipz |   Lite | LiteFrozen |
| --------------- | -----: | -----: | -----: | ---------: |
| IPv4 BGP, 1,000 |  87.34 |   6.61 |  17.53 |      16.01 |
| IPv4 BGP, 1M    | 337.60 |   3.77 |  95.64 |      23.87 |
| IPv6 BGP, 1,000 |  81.15 |   9.91 |  16.58 |      15.32 |
| IPv6 BGP, 1M    | 337.30 |  24.98 | 238.70 |     223.40 |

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
| IPv4 BGP, 1M          |  365.5 |   39.3 | 160.6 |      207.2 |
| IPv6 BGP, 1M          |  322.8 |  190.2 | 198.6 |      369.1 |
| IPv4 Clustered, 1M    |  365.6 |   45.4 | 309.9 |      439.4 |
| IPv6 Clustered, 1,000 |  139.6 |   87.2 | 272.7 |      593.9 |
| IPv6 Clustered, 1M    |  341.5 |  180.9 | 568.6 |    1,575.0 |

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
| Add 1,000 small sets and build, total               | 1,000 |      2.84 ms |  0.847 ms |
| Add 1,000 small sets and build, total               |    1M |    398.40 ms |  11.33 ms |
| Add one address and rebuild, total                  | 1,000 |     0.051 ms |  0.009 ms |
| Add one address and rebuild, total                  |    1M |     61.37 ms |   8.48 ms |
| Alternate 50 adds and 50 removes, then build, total |    1M |  2,661.00 ms | 516.30 ms |
| Union, per range                                    |    1M |    575.80 ns |  33.60 ns |
| Intersection, per range                             |    1M |    405.00 ns |  28.20 ns |
| Subtraction, per range                              |    1M |    231.60 ns |  34.29 ns |
| `Overlaps` on disjoint sets, per range              | 1,000 | 11,383.00 ns |  16.88 ns |
| `ContainsPrefix`, per query                         |    1M |      4.14 ms |   6.14 ns |
| `OverlapsPrefix`, per query                         |    1M |      7.66 ms |   5.24 ns |
| `Ranges`, IPv4, per range                           | 1,000 |      9.92 ns |   8.93 ns |
| `Ranges`, IPv4, per range                           |    1M |     12.52 ns |   7.92 ns |
| `Ranges`, IPv6, per range                           | 1,000 |      7.64 ns |   9.18 ns |
| `Ranges`, IPv6, per range                           |    1M |     13.18 ns |   9.37 ns |
| `Prefixes`, IPv4, per range                         |    1M |     56.29 ns |  26.44 ns |
| `Prefixes`, IPv6, per range                         |    1M |     63.59 ns |  22.48 ns |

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
| `AddrNext`, IPv6               |    13.42 |   1.56 |
| `AddrPrior`, IPv6              |    13.30 |   1.37 |
| `RangeOfPrefix`, IPv4          |    17.08 |   4.99 |
| `PrefixLastIP`, IPv4           |     7.03 |   2.43 |
| `IPRange.Prefix`, IPv4         |    19.86 |   6.45 |
| `IPRange.AppendPrefixes`, IPv4 |   405.20 | 156.60 |
| `IPRange.String`, IPv4         |   119.30 |  23.97 |
| `IPRange.IsValid`, IPv4        |     4.28 |   3.30 |
| `ParseIPRange`, IPv4           |    25.24 |  28.92 |
| `ParseIPRange`, IPv6           |    68.64 |  69.33 |
| `IPSet.ContainsRange`, IPv4    | 3,677.00 |  10.19 |
| `IPSet.ContainsRange`, IPv6    |   264.90 |  10.07 |

In these API tests, `Ranges` took longer in netipz for both address
families at 10 and 1,000 ranges. netipx copies the ranges it stores. netipz
constructs each address from the range boundaries.

### Nested jump tables

`BenchmarkNested` places almost every address in one bucket at each
level. A lookup in netipz visits at most 3 jump tables before a binary
search. The generator needs room for at least 2 levels, so it skips
IPv4 at 100,000 and 1M addresses.

Times are in ns per lookup. Memory is in bytes per stored range.

| Input         | netipx ns | netipz ns | netipx bytes | netipz bytes |
| ------------- | --------: | --------: | -----------: | -----------: |
| IPv4, 100     |      39.2 |      19.8 |         51.0 |         33.9 |
| IPv4, 1,000   |      60.6 |       7.8 |         49.4 |         23.9 |
| IPv6, 100     |      39.3 |      25.8 |         51.0 |         57.1 |
| IPv6, 1,000   |      61.6 |      33.3 |         49.4 |         48.5 |
| IPv6, 100,000 |     117.4 |      99.9 |         48.0 |         48.7 |
| IPv6, 1M      |     256.5 |     210.5 |         48.0 |         45.0 |

netipz used more memory per range than netipx on the IPv6 sets of
100 and 100,000 addresses. This input exercises the limit on table
depth. Other inputs may take longer.

## How to repeat the measurements

### Run the local benchmarks

From the netipz checkout, run these commands on Linux. Adjust the
core numbers for your CPU.

```sh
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
run_netipz_benchmark 2-3 "$ops" &
(
    run_netipz_benchmark 4-5 "^BenchmarkContainsRandom$/./././$impl"
    run_netipz_benchmark 4-5 '^BenchmarkNested$/././^input=nested$'
) &
(
    run_netipz_benchmark 6-7 "^BenchmarkContains$/./././$impl/$batch"
    run_netipz_benchmark 6-7 '^BenchmarkLatency$'
    run_netipz_benchmark 6-7 '^BenchmarkSmall$'
    run_netipz_benchmark 8-9 "^BenchmarkContains$/^shape=BGP$/./^n=(1000|1000000)$/$impl/$batch"
) &
wait

run_netipz_benchmark 0-1 '^BenchmarkEmptySet$'
build="^BenchmarkBuild$/^shape=(BGP|Clustered)$/./^n=1000000$/$impl"
run_netipz_benchmark 0-1 "$build|^BenchmarkBuild$/^shape=Clustered$/^fam=V6$/^n=1000$/$impl"
```

### Run iprbench

In the iprbench checkout at `af8e8f0`, set `NETIPZ` to the absolute
path of the netipz checkout. Use the same Go version as above.
[`check_routes.go`](check_routes.go) prints the route and range counts
and retained bytes per route. It also compares the aggregated
prefixes and checks every cold probe.

```sh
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
taskset -c 6 go test -cpu=1 -bench '^BenchmarkRouteRanges$' -benchmem \
    -count=7 -benchtime=500ms "$NETIPZ/bench/route_ranges_test.go"
```
