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
| before | The jump table at commit `a0e2fd4`, before the tuning below |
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
| IPv4 Singles, 1,000 | 61 | 8.3 | 5.8 | 9.4 |
| IPv4 Singles, 100,000 | 114 | 10.1 | 7.2 | 31.1 |
| IPv4 Singles, 1M | 250 | 17.2 | 14.5 | 74.8 |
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
| IPv6 Singles, 1,000 | 54.1 | 7.5 | 5.5 |
| IPv6 Singles, 100,000 | 109.0 | 12.9 | 10.3 |
| IPv6 Singles, 1M | 243.3 | 42.7 | 61.7 |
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
- IPv6 at 1M ranges costs 43 ns here, against 30 ns when the benchmark
  repeats one batch. The repeated batch leaves part of the set in the cache.
