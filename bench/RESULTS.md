# Benchmark results

We compared lookup time, build time and memory use across netipz,
netipx, `bart.Lite` and `bart.LiteFrozen` on generated IPv4 and IPv6 ranges.

- netipz had the lowest median lookup time in all 24 batch tests with
  a 50% hit rate and in 13 of 24 tests with fresh random addresses.
- In all 4 build tests with 1 million requested ranges, netipz used
  the fewest bytes per merged range. It had the lowest median build
  time per merged range in 3 of those tests.
- An empty set retained 24 bytes in netipx and 176 in netipz. On sets
  of 10 and 1,000 ranges, `Ranges` took less time in netipx.

## Test setup

On 2026-12-26 we used Go 1.27.5 on linux/amd64 with `GOAMD64=v1`.
We tested one CPU, an Intel Core Ultra 7 265K. Times and memory figures
are medians. Lower numbers are better.

| Name       | Package and type                                   | Lookup benchmark name |
| ---------- | -------------------------------------------------- | --------------------- |
| netipx     | `go4.org/netipx` at `3075585bcbeb`, `IPSet`        | `impl=netipx`         |
| netipz     | This package's exported `IPSet` and `IPSetBuilder` | `impl=public`         |
| Lite       | `github.com/gaissmai/bart` v0.31.2, mutable `Lite` | `impl=bart`           |
| LiteFrozen | The same version of bart, immutable `LiteFrozen`   | `impl=bart-frozen`    |

For generated inputs, the benchmarks give ranges to the set builders.
For bart, they split each range into prefixes and insert them into
`Lite`. For LiteFrozen they also call `AggregatePersist().Freeze()`.
Build times include these steps. Lookup times exclude them.

## Internet routing table

[iprbench at 607e5a9](https://github.com/gaissmai/iprbench/tree/607e5a9)
uses a bgp.tools snapshot of 1,342,524 routes, with 1,079,475 IPv4
routes and 263,049 IPv6 routes. We compared netipz with LiteFrozen on
one performance core.

### Lookups

netipz had a lower median lookup time than LiteFrozen in all 12 cases.
The IPv4 boundaries in this snapshot are dense enough for a bitmap and
all fall on /24s. One unaligned boundary makes netipz use the regular
jump table for the entire IPv4 set.

Each time is in ns per `Contains` call from 5 runs of 300 ms.
In cold mode, iprbench cycles through 1,048,576 addresses per case in
random order. Both sets returned the expected answer for all 4,194,304
cold probes. The prefixes from netipz matched the aggregated prefixes
from bart.

| Lookup    | Cold netipz | Cold LiteFrozen | Warm netipz | Warm LiteFrozen | Zipf netipz | Zipf LiteFrozen |
| --------- | ----------: | --------------: | ----------: | --------------: | ----------: | --------------: |
| IPv4 hit  |        3.69 |            8.95 |        3.54 |            9.58 |        3.39 |            8.82 |
| IPv4 miss |        3.44 |            5.41 |        3.22 |            5.22 |        3.34 |            4.55 |
| IPv6 hit  |       20.68 |           22.57 |       23.36 |           24.89 |       20.20 |           21.81 |
| IPv6 miss |        2.69 |            3.11 |        2.12 |            2.70 |        2.79 |            2.93 |

For large, sparse IPv6 sets, a 16 KiB table lets netipz reject
addresses in empty /14s before the search.

An empty bucket in an IPv6 jump table gives the exact rank without a
read from the boundary array. Checking for an empty bucket costs a
branch. netipz always checks tables with at least 524,288 boundaries.
For tables with 65,536 to 524,287 boundaries, it checks only if at
least 75% of the buckets are empty.

### Memory and build time per input route

The last two columns give bytes retained per **input route**. We measured
each size 3 times after garbage collection. The sample uses the first
1 million routes in the shuffled snapshot.

| Input routes | Merged ranges | netipz | LiteFrozen |
| -----------: | ------------: | -----: | ---------: |
|    1,000,000 |       238,291 |   6.08 |       5.49 |
|    1,342,524 |       141,576 |   3.32 |       3.53 |

The extra routes fill gaps between ranges. The full table has fewer
merged ranges than the sample. netipz used fewer bytes per route on
the full table, and LiteFrozen used fewer on the sample.

On the full table, a build took 133.0 ns per input route for netipz and
164.5 ns for LiteFrozen. We ran 3 builds per pass for 3 passes.

## Generated ranges

We ran each benchmark in this repository 3 times with
`-benchtime=150ms`. We used 4 performance cores except for the test
on efficiency cores. The API benchmarks ran on separate cores during
`BenchmarkContains` and part of `BenchmarkContainsRandom`.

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
| IPv4 Singles, 1,000     |  59.80 |   4.91 |   8.35 |      12.54 |
| IPv4 Singles, 100,000   | 115.30 |   5.58 |  27.65 |      19.71 |
| IPv4 Singles, 1M        | 253.70 |  11.21 |  60.93 |      32.92 |
| IPv4 BGP, 1,000         |  61.24 |   4.55 |   8.40 |      12.48 |
| IPv4 BGP, 100,000       | 116.00 |   5.66 |  21.01 |      14.06 |
| IPv4 BGP, 1M            | 242.10 |   4.22 |  26.72 |      13.63 |
| IPv4 Unaligned, 1,000   |  61.13 |   4.65 |  19.09 |      13.33 |
| IPv4 Unaligned, 100,000 | 116.00 |   5.79 |  47.22 |      25.22 |
| IPv4 Unaligned, 1M      | 259.80 |  11.63 |  79.36 |      50.58 |
| IPv4 Clustered, 1,000   |  58.55 |   8.20 |  15.17 |       9.57 |
| IPv4 Clustered, 100,000 | 112.80 |   9.98 |  20.89 |      12.83 |
| IPv4 Clustered, 1M      | 229.70 |  19.57 |  39.54 |      24.93 |
| IPv6 Singles, 1,000     |  61.63 |   6.48 |   9.05 |      13.51 |
| IPv6 Singles, 100,000   | 117.70 |  10.15 |  23.22 |      18.01 |
| IPv6 Singles, 1M        | 260.90 |  21.57 |  74.74 |      40.44 |
| IPv6 BGP, 1,000         |  59.04 |   6.44 |   8.99 |      13.25 |
| IPv6 BGP, 100,000       | 111.70 |  10.16 |  23.21 |      18.01 |
| IPv6 BGP, 1M            | 259.90 |  20.38 |  66.44 |      40.68 |
| IPv6 Unaligned, 1,000   |  61.04 |   6.24 |  20.62 |      14.95 |
| IPv6 Unaligned, 100,000 | 114.60 |  10.21 |  77.96 |      45.47 |
| IPv6 Unaligned, 1M      | 256.30 |  20.11 | 210.40 |     150.20 |
| IPv6 Clustered, 1,000   |  59.69 |  13.29 |  23.94 |      18.83 |
| IPv6 Clustered, 100,000 | 114.30 |  19.12 |  75.57 |      46.73 |
| IPv6 Clustered, 1M      | 257.40 |  33.67 | 197.10 |     109.30 |

### A new random address on each lookup

`BenchmarkContainsRandom` generates each batch with the timer stopped.
It draws IPv4 addresses from the whole address space and IPv6 addresses
from `2000::/3`. At 1M BGP prefixes, 8.8% of IPv4 queries and 0.09%
of IPv6 queries hit the set.

netipz had the lowest median lookup time in 13 cases, LiteFrozen in 9
and Lite in 2.

| Input                   | netipx | netipz |  Lite | LiteFrozen |
| ----------------------- | -----: | -----: | ----: | ---------: |
| IPv4 Singles, 1,000     |  55.96 |   3.66 |  4.06 |       4.55 |
| IPv4 Singles, 100,000   | 114.70 |   4.96 | 16.28 |      10.93 |
| IPv4 Singles, 1M        | 258.70 |  11.02 | 27.12 |      16.08 |
| IPv4 BGP, 1,000         |  55.84 |   3.51 |  3.94 |       4.44 |
| IPv4 BGP, 100,000       | 114.40 |   4.90 | 15.55 |      13.38 |
| IPv4 BGP, 1M            | 258.60 |   4.37 | 19.51 |      10.18 |
| IPv4 Unaligned, 1,000   |  56.69 |   3.59 |  4.49 |       2.70 |
| IPv4 Unaligned, 100,000 | 113.30 |   4.96 | 20.77 |      16.15 |
| IPv4 Unaligned, 1M      | 256.90 |  11.55 | 45.24 |      33.86 |
| IPv4 Clustered, 1,000   |  40.53 |   2.91 |  5.62 |       2.71 |
| IPv4 Clustered, 100,000 |  85.10 |   3.58 |  5.95 |       4.04 |
| IPv4 Clustered, 1M      | 118.70 |   7.55 | 20.57 |      12.06 |
| IPv6 Singles, 1,000     |  56.11 |   5.00 |  4.70 |       5.10 |
| IPv6 Singles, 100,000   | 112.20 |   9.46 |  9.06 |       5.54 |
| IPv6 Singles, 1M        | 253.50 |  31.68 | 48.50 |      30.24 |
| IPv6 BGP, 1,000         |  55.04 |   5.01 |  4.69 |       5.12 |
| IPv6 BGP, 100,000       | 111.20 |   9.44 |  9.04 |       5.58 |
| IPv6 BGP, 1M            | 255.40 |  32.13 | 49.08 |      29.54 |
| IPv6 Unaligned, 1,000   |  56.34 |   4.95 |  4.83 |       3.44 |
| IPv6 Unaligned, 100,000 | 112.10 |   9.45 | 12.47 |       7.96 |
| IPv6 Unaligned, 1M      | 253.70 |  31.35 | 56.27 |      33.71 |
| IPv6 Clustered, 1,000   |  40.46 |   4.16 |  5.37 |       2.89 |
| IPv6 Clustered, 100,000 |  82.81 |   3.90 | 13.68 |       9.99 |
| IPv6 Clustered, 1M      | 116.70 |   6.39 | 17.08 |       7.39 |

At 100,000 IPv6 BGP prefixes, a random lookup took 5.58 ns with
LiteFrozen and 9.44 ns with netipz. With half hits on the same set,
netipz took 10.16 ns and LiteFrozen took 18.01 ns.

### One lookup at a time

`BenchmarkLatency` uses the BGP input and the same mix of hits and misses
as the first batch. Each result determines the index of the next query,
so the CPU cannot overlap lookups.

| Input         | netipx | netipz |   Lite | LiteFrozen |
| ------------- | -----: | -----: | -----: | ---------: |
| IPv4, 1,000   |  61.70 |   8.86 |  15.93 |      14.75 |
| IPv4, 100,000 | 117.10 |  15.30 |  25.93 |      20.82 |
| IPv4, 1M      | 246.50 |  15.31 |  29.71 |      25.63 |
| IPv6, 1,000   |  59.94 |  11.78 |  16.01 |      15.70 |
| IPv6, 100,000 | 115.40 |  24.49 |  47.34 |      21.01 |
| IPv6, 1M      | 256.30 |  58.10 | 163.40 |      50.33 |

LiteFrozen had a lower median than netipz on the two larger IPv6 sets.
On the 1M IPv4 set, a lookup in netipz took 15.31 ns in this test and
4.22 ns in the batch.

### Small sets

`BenchmarkSmall` uses BGP prefixes and batches with half hits.
Lite had the lowest median for 4 IPv6 prefixes. netipz had the lowest
median for the other 9 inputs.

| Input     | netipx | netipz | Lite | LiteFrozen |
| --------- | -----: | -----: | ---: | ---------: |
| IPv4, 1   |   9.65 |   2.33 | 5.27 |       9.14 |
| IPv4, 4   |  17.49 |   3.84 | 5.25 |       9.11 |
| IPv4, 16  |  26.55 |   2.80 | 6.14 |       9.57 |
| IPv4, 64  |  35.29 |   3.12 | 6.23 |      10.15 |
| IPv4, 256 |  45.70 |   3.07 | 9.02 |      13.48 |
| IPv6, 1   |  10.30 |   3.27 | 5.37 |       9.09 |
| IPv6, 4   |  17.15 |   6.70 | 5.20 |       9.09 |
| IPv6, 16  |  24.75 |   6.10 | 9.01 |      13.38 |
| IPv6, 64  |  33.88 |   5.22 | 8.38 |      13.05 |
| IPv6, 256 |  44.06 |   4.33 | 7.78 |      12.08 |

### Efficiency cores

We repeated the BGP batch with half hits on 4 efficiency cores of the
same CPU.

| Input           | netipx | netipz |   Lite | LiteFrozen |
| --------------- | -----: | -----: | -----: | ---------: |
| IPv4 BGP, 1,000 |  87.10 |   6.60 |  17.57 |      19.53 |
| IPv4 BGP, 1M    | 315.50 |   4.72 |  82.50 |      38.46 |
| IPv6 BGP, 1,000 |  81.07 |   8.87 |  16.65 |      19.23 |
| IPv6 BGP, 1M    | 333.80 |  22.23 | 113.90 |      92.36 |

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
| IPv4 BGP, 1M          |   48.0 |   11.7 |  32.2 |       12.4 |
| IPv6 BGP, 1M          |   48.0 |   36.2 |  75.5 |       46.6 |
| IPv4 Clustered, 1M    |   48.0 |   18.6 |  57.4 |       27.2 |
| IPv6 Clustered, 1,000 |   49.2 |   45.8 | 235.7 |      679.8 |
| IPv6 Clustered, 1M    |   48.0 |   40.6 | 233.6 |      154.3 |

The second table gives build time in ns per merged range.

| Input                 | netipx | netipz |  Lite | LiteFrozen |
| --------------------- | -----: | -----: | ----: | ---------: |
| IPv4 BGP, 1M          |  337.8 |  131.7 | 121.9 |      194.4 |
| IPv6 BGP, 1M          |  344.8 |  154.1 | 185.3 |      335.3 |
| IPv4 Clustered, 1M    |  322.2 |  133.8 | 272.4 |      397.9 |
| IPv6 Clustered, 1,000 |  136.7 |   84.9 | 261.2 |      543.8 |
| IPv6 Clustered, 1M    |  344.4 |  168.7 | 521.0 |    1,353.0 |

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
| Add 1,000 small sets and build, total               | 1,000 |      2.55 ms |  0.882 ms |
| Add 1,000 small sets and build, total               |    1M |    384.60 ms |   9.33 ms |
| Add one address and rebuild, total                  | 1,000 |     0.026 ms |  0.009 ms |
| Add one address and rebuild, total                  |    1M |     42.89 ms |   8.15 ms |
| Alternate 50 adds and 50 removes, then build, total |    1M |  2,093.00 ms | 500.20 ms |
| Union, per range                                    |    1M |    523.10 ns |  25.90 ns |
| Intersection, per range                             |    1M |    334.50 ns |  21.44 ns |
| Subtraction, per range                              |    1M |    188.70 ns |  26.72 ns |
| `Overlaps` on disjoint sets, per range              | 1,000 | 11,037.00 ns |  16.72 ns |
| `ContainsPrefix`, per query                         |    1M |      3.59 ms |   7.24 ns |
| `OverlapsPrefix`, per query                         |    1M |      7.40 ms |   7.41 ns |
| `Ranges`, IPv4, per range                           | 1,000 |      4.05 ns |   4.49 ns |
| `Ranges`, IPv4, per range                           |    1M |     16.82 ns |   6.07 ns |
| `Ranges`, IPv6, per range                           | 1,000 |      6.86 ns |   7.10 ns |
| `Ranges`, IPv6, per range                           |    1M |     11.57 ns |   7.28 ns |
| `Prefixes`, IPv4, per range                         |    1M |     53.47 ns |  12.53 ns |
| `Prefixes`, IPv6, per range                         |    1M |     55.82 ns |  19.30 ns |

The prefix benchmarks use 4,096 queries per batch. netipx scans ranges
for these queries. netipz looks up the first address and checks the
next boundary. The `Overlaps` test uses disjoint sets so it cannot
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
| `AddrNext`, IPv6               |    13.32 |   1.54 |
| `AddrPrior`, IPv6              |    13.18 |   1.36 |
| `RangeOfPrefix`, IPv4          |    17.00 |   4.93 |
| `PrefixLastIP`, IPv4           |     6.92 |   2.41 |
| `IPRange.Prefix`, IPv4         |    19.74 |   6.41 |
| `IPRange.AppendPrefixes`, IPv4 |   400.70 | 155.80 |
| `IPRange.String`, IPv4         |   123.10 |  25.07 |
| `IPRange.IsValid`, IPv4        |     4.22 |   3.29 |
| `ParseIPRange`, IPv4           |    24.47 |  25.96 |
| `ParseIPRange`, IPv6           |    67.79 |  68.67 |
| `IPSet.ContainsRange`, IPv4    | 3,596.00 |  10.00 |
| `IPSet.ContainsRange`, IPv6    |   263.30 |   9.52 |

For sets of 10 and 1,000 ranges, `Ranges` took longer in netipz for
both address families. netipx copies the ranges it stores. netipz
constructs each address from the range boundaries.

### Nested jump tables

`BenchmarkNested` places almost every address in one bucket at each
level. A lookup in netipz visits at most 3 jump tables before a binary
search. The generator needs room for at least 2 levels, so it skips
IPv4 at 100,000 and 1M addresses.

Times are in ns per lookup. Memory is in bytes per stored range.

| Input         | netipx ns | netipz ns | netipx bytes | netipz bytes |
| ------------- | --------: | --------: | -----------: | -----------: |
| IPv4, 100     |      38.0 |      19.2 |         51.0 |         33.9 |
| IPv4, 1,000   |      58.5 |       7.7 |         49.4 |         23.9 |
| IPv6, 100     |      38.3 |      24.7 |         51.0 |         57.1 |
| IPv6, 1,000   |      60.0 |      32.8 |         49.4 |         48.5 |
| IPv6, 100,000 |     113.9 |      95.2 |         48.0 |         48.7 |
| IPv6, 1M      |     251.9 |     195.0 |         48.0 |         45.0 |

netipz used more memory per range than netipx on the IPv6 sets of
100 and 100,000 addresses. This input exercises the limit on table
depth. Other inputs may take longer.

## How to repeat the measurements

### Run the local benchmarks

From the netipz checkout, run these commands on Linux. The core
numbers are for the test CPU. We started `BenchmarkAPI` with the first
batch test and waited for both groups before measuring builds.

```sh
cd bench
export GOMAXPROCS=4 GOAMD64=v1
run_netipz_benchmark() {
    taskset -c "$1" go test -run '^$' -bench "$2" -benchtime=150ms -count=3
}
impl='^impl=(netipx|public|bart|bart-frozen)$'
batch='^mix=Uniform$/^hit=0.5$'

run_netipz_benchmark 0,1,6,7 '^BenchmarkAPI$' &
api_pid=$!
run_netipz_benchmark 2-5 "^BenchmarkContains$/./././$impl/$batch"
run_netipz_benchmark 2-5 "^BenchmarkContainsRandom$/./././$impl"
run_netipz_benchmark 2-5 '^BenchmarkLatency$'
run_netipz_benchmark 2-5 '^BenchmarkSmall$'
run_netipz_benchmark 2-5 '^BenchmarkNested$/././^input=nested$'
run_netipz_benchmark 8-11 "^BenchmarkContains$/^shape=BGP$/./^n=(1000|1000000)$/$impl/$batch"
wait "$api_pid"

run_netipz_benchmark 2-5 '^BenchmarkEmptySet$'
run_netipz_benchmark 2-5 "^BenchmarkBuild$/^shape=(BGP|Clustered)$/./^n=1000000$/$impl"
run_netipz_benchmark 2-5 "^BenchmarkBuild$/^shape=Clustered$/^fam=V6$/^n=1000$/$impl"
run_netipz_benchmark 2-5 '^BenchmarkOps$/^fam=V4$/^n=(1000|1000000)$/./^op=(AddSetLoop|AddOneRebuild|Churn100|Union|Intersect|Subtract|ContainsPrefix|OverlapsPrefix|Ranges|Prefixes)$'
run_netipz_benchmark 2-5 '^BenchmarkOps$/^fam=V4$/^n=1000$/./^op=Overlaps$'
run_netipz_benchmark 2-5 '^BenchmarkOps$/^fam=V6$/^n=(1000|1000000)$/./^op=(Ranges|Prefixes)$'
```

### Run iprbench

In the iprbench checkout at `607e5a9`, set `NETIPZ` to the absolute
path of the netipz checkout. Use the same Go version as above.
[`check_routes.go`](check_routes.go) prints the route and range counts,
compares the aggregated prefixes and checks every cold probe.

```sh
export GOAMD64=v1
go mod edit -replace "github.com/oschwald/netipz=$NETIPZ"
go run "$NETIPZ/bench/check_routes.go"
run_route_benchmark() {
    taskset -c 2 go test -p 1 -cpu=1 -run '^$' -bench "$1" \
        -count="$2" -benchtime="$3" ./netipz ./litefrozen
}
run_route_benchmark '^BenchmarkContains$/./^data=tier1$' 5 300ms
run_route_benchmark '^BenchmarkBuild$/./^data=tier1$' 3 3x
run_route_benchmark '^BenchmarkSize$/./^data=tier1$/./^n=1M$' 3 1x
```

For the full table, set `common.SizeRoutes` to `[]int{1_342_524}`
and run `run_route_benchmark '^BenchmarkSize$/./^data=tier1$' 3 1x`.
