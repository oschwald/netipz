# Benchmark results

Status: preliminary. Each number is from one benchmark pass. Repeat passes
of the same cell agreed within about 1% when the benchmark was pinned, but
the final report still needs `-count 10` and `benchstat`.

## Environment

- CPU: Intel Core Ultra 7 265K. The jump, before, and bart columns ran
  pinned to performance cores (`taskset -c 2-5`), `GOMAXPROCS=4`,
  `-benchtime 1s`.
- Go 1.27.5, linux/amd64
- `bart` v0.30.0, `netipds` v0.1.11, `mmdbwriter` v1.2.0,
  `maxminddb-golang` v2.9.1, netipx at `3075585bcbeb`
- Date: 2026-12-09

## What was measured

`Contains` over a batch of 65,536 addresses, half of them in the set, in
random order. The tables show ns per lookup.

| Column | What it is |
| --- | --- |
| netipx | `netipx.IPSet`. From an earlier pass that was not pinned, with `-benchtime 300ms` |
| before | The jump table in the commit before "Rework the jump tables for lookup throughput" |
| jump | The jump table now |
| bart | `bart.Lite`, each range inserted as its prefixes |

Input shapes:

- Singles: single addresses at random, as in a blocklist.
- BGP: aligned prefixes with lengths like a routing table.
- Unaligned: ranges with no prefix alignment, as in a GeoIP CSV.
- Clustered: 90% of the ranges in 4 small blocks.

## Contains, ns per lookup

| Input | netipx | before | jump | bart |
| --- | ---: | ---: | ---: | ---: |
| IPv4 Singles, 1,000 | 59 | 8.3 | 5.8 | 9.7 |
| IPv4 Singles, 100,000 | 114 | 10.1 | 7.2 | 31.3 |
| IPv4 Singles, 1M | 252 | 17.2 | 14.1 | 60.5 |
| IPv4 BGP, 1,000 | 58 | 8.6 | 5.4 | 9.6 |
| IPv4 BGP, 100,000 | 116 | 9.9 | 7.2 | 26.3 |
| IPv4 BGP, 1M | 237 | 16.0 | 13.4 | 28.1 |
| IPv4 Unaligned, 1,000 | 63 | 8.4 | 5.6 | 21.6 |
| IPv4 Unaligned, 100,000 | 114 | 10.1 | 7.3 | 50.0 |
| IPv4 Unaligned, 1M | 256 | 17.4 | 14.6 | 102.4 |
| IPv4 Clustered, 1,000 | 59 | 11.6 | 10.3 | 16.4 |
| IPv4 Clustered, 100,000 | 112 | 22.5 | 12.7 | 23.7 |
| IPv4 Clustered, 1M | 225 | 35.1 | 23.4 | 42.7 |
| IPv6 Singles, 1,000 | 60 | 21.6 | 10.1 | 11.5 |
| IPv6 Singles, 100,000 | 113 | 32.1 | 14.7 | 27.9 |
| IPv6 Singles, 1M | 263 | 80.2 | 29.4 | 67.0 |
| IPv6 BGP, 1,000 | 57 | 21.8 | 9.7 | 11.5 |
| IPv6 BGP, 100,000 | 117 | 32.3 | 14.3 | 27.7 |
| IPv6 BGP, 1M | 239 | 77.5 | 30.9 | 64.2 |
| IPv6 Unaligned, 1,000 | 59 | 21.4 | 9.7 | 68.4 |
| IPv6 Unaligned, 100,000 | 119 | 32.2 | 14.7 | 330.9 |
| IPv6 Unaligned, 1M | 248 | 78.4 | 30.2 | 528.7 |
| IPv6 Clustered, 1,000 | 61 | 34.3 | 19.1 | 64.8 |
| IPv6 Clustered, 100,000 | 113 | 67.3 | 26.2 | 254.2 |
| IPv6 Clustered, 1M | 238 | 156.8 | 47.5 | 479.6 |

Geometric mean of before divided by jump: 1.80 on these 24 cells. On the
48 cells with skewed or sorted queries it is 1.92, and on the 48 cells with
all hits or all misses it is 1.87. No cell of the 120 got slower. The
smallest gain is 1.05 (IPv4 Unaligned, 1M, all hits).

The 3 IPv4 Singles rows were measured again after a fix to the query
generator, except for the "before" column. The generator drew the random
misses from the stream that made the set, so every random miss was an
address of the set and was replaced by an address just after a range. The
jump table numbers did not change. `bart` at 1M went from 74.8 to 60.5.

`netipds` and the in-memory MMDB are not in the table. In the first pass
both were slower than netipx on most inputs, and slower than the plain
boundary array on all of them.

## Memory and build

Five iterations per cell.

| Input | Implementation | Bytes per range | Build, ns per range |
| --- | --- | ---: | ---: |
| IPv4 BGP, 1M | netipx | 48.0 | 318 |
| IPv4 BGP, 1M | jump | 13.3 | 119 |
| IPv6 BGP, 1M | netipx | 48.0 | 307 |
| IPv6 BGP, 1M | jump | 36.2 | 149 |
| IPv4 Clustered, 1M | jump | 18.8 | 120 |
| IPv6 Clustered, 1M | jump | 40.6 | 154 |
| IPv6 Clustered, 1,000 | jump | 46.2 | 76 |

From the first smoke pass, for scale: `bart` used 710 to 820 bytes per
range, `netipds` 217, and the MMDB 540 to 1050.

## What made the difference

In order of effect:

1. **The IPv6 key conversion.** `netip.Addr.As16` returns a 16-byte array,
   and the copy of that array reads 16 bytes that were written as two
   8-byte stores. The CPU cannot forward that read from its store buffer.
   The stall cost about 4 ns for each conversion and stopped the CPU from
   running lookups at the same time. `Addr.AppendBinary` into a stack buffer
   has no stall. This change alone halved every IPv6 number.
2. **A short window in place of a search.** A lookup reads one table entry,
   then counts the boundaries at or below the key in the 4 array entries
   that start at the bucket. The table has one bucket for each 1 to 2
   boundaries, because the bucket count is a power of two.
   A CPU runs many lookups at the same time only if few instructions wait on
   each cache miss. A 16-entry window with a table of a quarter of the size
   was 2 to 3 times slower at every set size, and so was a binary search
   over a window.
3. **A jump table inside a full bucket.** A bucket with more than 32
   boundaries gets a table of its own on the next bits of the key. This
   took IPv6 Clustered at 1M from 157 ns to 48 ns.
4. **A branch-free binary search** for IPv4, where a search is still
   needed. A search that branches on each comparison spends most of its
   time on mispredictions when the queries are random.

Things that did not help:

- A table of more than one bucket for each boundary. The table then falls
  out of the L2 cache.
- A branch-free binary search for IPv6 arrays of 100,000 ranges and more.
- Four counters in place of one in the loop over a 16-entry window.

## Open

- These numbers measure batch throughput. A single cold lookup pays the
  full latency of two cache misses, and no layout here was tuned for that.
- IPv4 Clustered at 1,000 ranges gained the least, 1.13 times. IPv4 at 1M
  ranges gained 1.2 times. The table (4 MB) and the
  array (8 MB) are both out of the L2 cache at that size.
- The jump column is the internal layout, called through a small adapter.
  The `public` implementation in the benchmark is the exported `IPSet`. In
  12 cells (BGP and Clustered, both families, 3 sizes) it was within 2% of
  the jump column, except IPv6 Clustered at 1M (52.8 ns against 49.2 ns in
  one pass). Build cost and memory were the same.

## A new random address on each lookup

`BenchmarkContainsRandom` makes a new batch of random addresses for each
pass over the set, with the timer stopped. No address repeats, so the CPU
cannot learn the queries and the caches hold only what earlier random
lookups left there.

An IPv4 address is random over the whole space. An IPv6 address is random
in `2000::/3`. Almost every lookup is a miss: the hit rate is 0% to 1%,
except IPv4 BGP at 1M (9%) and IPv4 Unaligned at 100,000 (7%) and 1M (23%).

One pass, pinned, `-benchtime 1s`. ns per lookup.

| Input | netipx | jump | bart |
| --- | ---: | ---: | ---: |
| IPv4 Singles, 1,000 | 55.4 | 4.5 | 4.5 |
| IPv4 Singles, 100,000 | 111.1 | 6.6 | 17.2 |
| IPv4 Singles, 1M | 245.6 | 13.4 | 26.1 |
| IPv4 BGP, 1,000 | 55.4 | 4.4 | 4.5 |
| IPv4 BGP, 100,000 | 111.4 | 6.5 | 20.4 |
| IPv4 BGP, 1M | 242.3 | 12.9 | 20.8 |
| IPv4 Unaligned, 1,000 | 54.6 | 4.4 | 4.1 |
| IPv4 Unaligned, 100,000 | 112.2 | 6.7 | 24.7 |
| IPv4 Unaligned, 1M | 243.4 | 13.4 | 46.7 |
| IPv4 Clustered, 1,000 | 40.8 | 3.9 | 5.2 |
| IPv4 Clustered, 100,000 | 83.3 | 5.1 | 6.7 |
| IPv4 Clustered, 1M | 122.5 | 9.8 | 18.8 |
| IPv6 Singles, 1,000 | 54.5 | 7.3 | 5.5 |
| IPv6 Singles, 100,000 | 109.8 | 12.8 | 11.1 |
| IPv6 Singles, 1M | 238.2 | 45.1 | 55.2 |
| IPv6 BGP, 1,000 | 53.1 | 7.5 | 5.5 |
| IPv6 BGP, 100,000 | 108.6 | 12.9 | 10.2 |
| IPv6 BGP, 1M | 245.2 | 43.0 | 53.4 |
| IPv6 Unaligned, 1,000 | 53.5 | 7.4 | 5.4 |
| IPv6 Unaligned, 100,000 | 107.2 | 12.9 | 16.0 |
| IPv6 Unaligned, 1M | 239.9 | 42.5 | 71.9 |
| IPv6 Clustered, 1,000 | 40.1 | 6.5 | 5.1 |
| IPv6 Clustered, 100,000 | 82.5 | 8.7 | 12.3 |
| IPv6 Clustered, 1M | 114.4 | 15.6 | 17.7 |

- Against netipx the jump table is 5.6 to 18.8 times faster. The geometric
  mean is 10.3.
- Against `bart` the geometric mean is 1.34 in favor of the jump table.
  `bart` is faster by 20% to 30% in 6 IPv6 cells: all 4 shapes at 1,000
  ranges, and Singles and BGP at 100,000. It is also 7% faster for IPv4
  Unaligned at 1,000. Almost every query here is a miss, and a random IPv6
  address leaves a trie after a few bits. The jump table still pays the
  key conversion and one table read.
- The 3 IPv6 Singles rows were measured again with a random stream that
  the set generator does not use. The old stream was the one that made
  the set.
- IPv6 at 1M ranges costs 43 ns here, against 30 ns when the benchmark
  repeats one batch. The repeated batch leaves part of the set in the cache.

## Where netipx could be better

`bench/ops_test.go` holds these benchmarks. One pass each, pinned as above.
"Ours" is the exported `IPSet`.

### Builder and set operations

IPv4 sets with lengths like a routing table. IPv6 gave the same ranking.

| Operation | n | netipx | ours |
| --- | ---: | ---: | ---: |
| Add 1,000 sets of 10 ranges to a builder with n ranges, then build | 1,000 | 2.5 ms | 0.9 ms |
| | 1M | 373 ms | 9.5 ms |
| Add 1 address and build again | 1,000 | 0.026 ms | 0.009 ms |
| | 1M | 46 ms | 8.0 ms |
| 50 single adds and 50 single removes in turn, then build | 1M | 2,100 ms | 492 ms |
| Union of 2 sets, per range | 1M | 502 ns | 25 ns |
| Intersect, per range | 1M | 271 ns | 20 ns |
| Subtract, per range | 1M | 173 ns | 25 ns |
| `Overlaps` with a set that shares no address, per range | 1,000 | 11,355 ns | 17 ns |
| `ContainsPrefix`, IPv4, per query | 1M | 3.6 ms | 76 ns |
| `OverlapsPrefix`, IPv4, per query | 1M | 7.5 ms | 75 ns |
| `Ranges`, IPv4, per range | 1,000 | 3.3 ns | 4.4 ns |
| | 1M | 13.8 ns | 6.9 ns |
| `Ranges`, IPv6, per range | 1,000 | 5.2 ns | 6.8 ns |
| | 1M | 16.7 ns | 12.1 ns |
| `Prefixes`, IPv4, per range | 1M | 45 ns | 11 ns |
| `Prefixes`, IPv6, per range | 1M | 55 ns | 18 ns |

- The first row was 14 times slower than netipx before the builder
  learned to keep the ranges of a small set for one later merge (36 ms and
  5,049 ms).
- netipx scans every range for `ContainsRange`, `OverlapsRange` and the
  prefix forms, and compares every pair of ranges for `Overlaps`. One
  `Overlaps` call on 2 sets of 100,000 ranges took 110 seconds.
- `Ranges` is about 1.3 times slower than netipx at 1,000 ranges and
  faster from 100,000 ranges. netipx stores the ranges and copies them.
  This package stores integers and makes each address.
- `Ranges` took 16 ns per IPv4 range and 31 ns per IPv6 range at first.
  It now writes each address straight to its place in the result. A range
  that is made first and then copied costs a store-forwarding stall. For
  IPv6 it also writes the bytes of 16 ranges before it reads them back.
- `Prefixes` and `RemoveFreePrefix` work from the stored integers and do
  not call `Ranges`. `Prefixes` is 3 to 6 times faster than netipx.
- `ContainsRange`, `OverlapsRange` and the prefix forms do one search.

### Every function against netipx

`BenchmarkAPI` in `bench/api_test.go` calls every exported function and
method of both packages with the same input. It has 216 cases and reports
time and allocations.

```sh
cd bench
go test -run '^$' -bench API -benchtime 150ms -count 3
```

The functions that are not part of `IPSet` have 72 cases. With the best of
3 runs, none is more than 5% slower than netipx, and none allocates more.
The largest gains:

| Function | netipx | netipz |
| --- | ---: | ---: |
| `AddrNext`, `AddrPrior`, IPv6 | 12.9 ns | 1.5 ns |
| `RangeOfPrefix`, IPv4 | 16.6 ns | 5.2 ns |
| `PrefixLastIP`, IPv4 | 6.8 ns | 2.6 ns |
| `IPRange.Prefix`, IPv4 | 19.3 ns | 6.4 ns |
| `IPRange.AppendPrefixes`, IPv4, many prefixes | 400 ns | 153 ns |
| `IPRange.String`, IPv4 | 120 ns, 5 allocations | 42 ns, 3 allocations |
| `IPRange.IsValid` | 4.2 ns | 3.2 ns |

The conversions from `net.IP` and `net.IPNet`, the parsers and the text
marshalers take the same time in both packages, because both call the
same standard library functions.

The `IPSet` and `IPSetBuilder` methods have 144 cases, on sets of 10 and
1,000 ranges. 6 cases are slower than netipx:

- `Ranges` at both sizes: 1.1 times for IPv4 and 1.5 times for IPv6.
- `ContainsRange` with a hit in a set of 10 ranges: 1.1 times (11 ns and
  10 ns for IPv4). netipx finds the range in a scan of 5 entries.

No case allocates more than netipx.

### One lookup at a time

In `BenchmarkLatency` the index of each query depends on the result of the
lookup before it, so the CPU cannot overlap lookups. The step to the next
index has no branch, and each pass uses each of the 65,536 addresses once.
ns per lookup.

| Set | netipx | ours | bart |
| --- | ---: | ---: | ---: |
| IPv4, 1,000 | 60 | 10.6 | 16.6 |
| IPv4, 100,000 | 115 | 17.0 | 31.2 |
| IPv4, 1M | 237 | 38.3 | 32.2 |
| IPv6, 1,000 | 58 | 12.6 | 17.8 |
| IPv6, 100,000 | 113 | 25.7 | 47.5 |
| IPv6, 1M | 243 | 64.3 | 94.5 |

A lookup costs 1.3 to 2.9 times what it costs in a batch. `bart` is 16%
faster for IPv4 at 1M ranges. In every other cell the ranking is the one
of the batch tables.

Two earlier versions of this benchmark gave numbers that were too low.
The first picked the step with a branch. The CPU predicted that branch
for about half of the lookups and started the next lookup early (25.9
for IPv4 at 1M). The second stepped by 1 or 3 and went around the
addresses twice, so the second round found some cache lines warm (50.3
for IPv6 at 1M).

### Small sets

ns per lookup, half of the queries in the set.

| Ranges | IPv4 netipx | IPv4 ours | IPv6 netipx | IPv6 ours |
| ---: | ---: | ---: | ---: | ---: |
| 1 | 9.5 | 5.7 | 10.3 | 7.9 |
| 4 | 17.3 | 4.8 | 17.8 | 8.8 |
| 16 | 26.5 | 3.9 | 25.5 | 9.2 |
| 64 | 36.5 | 4.2 | 34.5 | 8.0 |
| 256 | 46.2 | 4.1 | 45.2 | 6.9 |

### Efficiency cores

The same benchmark on the efficiency cores of this CPU, which are a
different design (`taskset -c 8-11`). ns per lookup, BGP shape.

| Set | netipx | ours | bart |
| --- | ---: | ---: | ---: |
| IPv4, 1,000 | 87 | 7.6 | 16.8 |
| IPv4, 1M | 320 | 15.3 | 55.6 |
| IPv6, 1,000 | 81 | 14.3 | 18.3 |
| IPv6, 1M | 315 | 39.7 | 157.8 |

No other CPU was measured, and no ARM CPU.

### A set made to defeat the jump tables

`nestedRanges` in `bench/ops_test.go` makes a set in which each table has
one address alone and every other address in one bucket. With no limit the
tables nested 18 deep for IPv6, and a lookup in a set of 100 addresses took
95 ns against 38 ns for netipx, with 163 bytes per range.

A lookup now walks at most 3 tables, and the search inside a bucket has no
branch up to 4,096 boundaries. ns per lookup, and bytes per range:

| Set | netipx | ours | netipx bytes | ours bytes |
| --- | ---: | ---: | ---: | ---: |
| IPv4, 100 | 38 | 21 | 49 | 33 |
| IPv6, 100 | 38 | 29 | 49 | 56 |
| IPv6, 1,000 | 60 | 38 | 49 | 48 |
| IPv6, 100,000 | 117 | 100 | 48 | 48 |
| IPv6, 1M | 254 | 201 | 48 | 45 |

IPv4 has rows only for 100 addresses. For a larger IPv4 set the 32 bits
have no room for a table inside a bucket of a table, so no such set
exists and the benchmark skips those cases.

For this input the lookup is a binary search over integers. It stays
faster than netipx, by 15% to 45% for IPv6. The 56 bytes per range for
100 IPv6 addresses is the only measured case above netipx in memory. No
proof says that this input is the worst one.

The 2 changes made the 24 cells of the first table 3% faster in the
geometric mean. The largest loss was 4% (IPv4 Singles, 100,000).
