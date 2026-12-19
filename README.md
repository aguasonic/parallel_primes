# parallel_prime

A Go CLI that counts and generates prime numbers up to N using as many
workers as there are available CPU cores (detected at runtime via
`runtime.NumCPU()`, overridable with `-workers`).

It runs a **pure-Go segmented sieve of Eratosthenes with mod-30 wheel
factorization**, parallelized across cores, using only the standard library.
No cgo, no third-party dependencies.

## Features

- **Parallel segmented sieve** — one worker per CPU core, dynamic load
  balancing through a lock-free atomic segment queue.
- **Memory-light counting** — byte-array segments (128 KiB each, one byte
  per wheel candidate); total memory is O(segment + base primes), not O(N).
- **Mod-30 wheel** — only numbers coprime to 30 are sieved, skipping ~73% of
  candidates; precomputed position-delta tables keep the inner loop
  modulo-free, and each composite mark is a single byte store.
- **64-bit safe up to 2^64** — exact integer `isqrt` with overflow-free
  correction near 2^64, overflow guards on candidate multiples; verified
  correct at N = 2^32 (π(2^32) = 203,280,221).
- **Palindromic primes** — `-palindromic` prints only the primes that read
  the same both ways in base 10 (2, 3, 5, 7, 11, 101, 131, …), sorted.
- **Cancellation** — Ctrl+C (SIGINT/SIGTERM) stops the run cleanly through
  `context.Context`.
- **Accuracy gates** — table-driven π tests, a determinism gate
  (1 worker == all workers), native fuzzing.

## Build

Requires Go 1.25 or newer.

```sh
make build        # or: go build -o parallel_prime .
```

## Usage

```
Usage: parallel_prime [-workers N] [-print] [-palindromic] N
```

- `N` — upper bound; counts (or prints) all primes ≤ N. Parsed as `uint64`;
  the maximum is **18,446,744,073,709,551,615** (2^64 − 1) — larger values
  are rejected with exit code 2. Note the listing paths (`-print`,
  `-palindromic`) hold all primes in RAM, so their practical maximum is far
  below 2^64 even though the count path stays memory-light.
- `-workers N` — pin the worker count (default: `runtime.NumCPU()`).
- `-print` — print all primes sorted instead of only the count. Memory
  heavy for huge N (holds all π(N) primes in RAM; a warning is printed
  above N = 10^9). The count path stays streaming and memory-light.
- `-palindromic` — print only palindromic primes (same digits left-to-right
  and right-to-left in base 10) sorted ascending; implies listing, works
  without `-print`. Same memory profile as `-print`.

Examples:

```sh
./parallel_prime 1000000000
# 50847534
# pi(1000000000) = 50847534 in ~27ms (18 workers)   [stderr]

./parallel_prime -print 100
# 2 3 5 7 ... 97 (one per line), then the summary on stderr

./parallel_prime -workers 4 4294967296
# 203280221

./parallel_prime -palindromic 1000
# 2 3 5 7 11 101 131 ... 929 (20 values, one per line)
```

Makefile shortcuts:

```sh
make run UPPER_BOUND=1000000   # build + run up to UPPER_BOUND
make test            # unit + fuzz-seed
make race            # tests under the race detector
make fuzz FUZZTIME=25s
make bench           # benchmarks
make fmt vet clean help
```

## Performance

Count-path throughput (byte-array engine, `Count` API, measured with
`make bench` on an Apple M5 Max, 18 workers — 6 P + 12 E cores):

| Bound  | π(N)        | Time (18 workers) | Time (1 worker) |
|--------|-------------|-------------------|-----------------|
| 10^8   | 5,761,455   | ~2.7 ms           | —               |
| 10^9   | 50,847,534  | ~26 ms            | ~337 ms         |
| 10^10  | 455,052,511 | ~317 ms           | —               |

The 10^10 figure uses the default 2^17-position segments; larger segments
trade ~25% of the 10^8 throughput for ~10–15% at 10^10 (sweep data in the
checkpoint). Every benchmark iteration is gated on the known π value, so a
speed change that breaks correctness fails loudly.

The vendored [primesieve](https://primesieve.org) C++ reference remains
faster at 10^9 (~7 ms wall in past measurements) — an architectural gap
(bucket sieve + SIMD) that the pure-Go constraint excludes.

Full benchmark records, engine A/B data, and segment sweeps:
[`CHECKPOINT.md`](CHECKPOINT.md) (step 9); design history:
[`PLAN.md`](PLAN.md).

## How it works

1. **Base primes** — a sequential sieve finds all primes ≤ `isqrt(N)`.
2. **Segmented wheel sieve** — N is covered in small segments; each segment
   is a byte-array `[]uint8` over wheel positions (residues mod 30 in
   {1, 7, 11, 13, 17, 19, 23, 29}), one byte per candidate. Each base prime
   marks its candidate multiples with a single byte store using precomputed
   per-slot position deltas; priming is a memset and primes are the bytes
   left at zero.
3. **Parallelism** — workers claim segments through a shared atomic index,
   each owning a reusable segment buffer and local accumulator; no locks in
   the hot loop. The count path just sums the surviving bytes (branchless).
4. **Ordering** — parallel output is unordered by design; `-print` sorts
   downstream with `slices.Sort`.

### Go API

```go
// Count returns the number of primes <= upperBound, sieved in parallel.
func Count(ctx context.Context, upperBound uint64) (uint64, error)

// Generate yields primes <= upperBound in unspecified order; sort downstream.
func Generate(ctx context.Context, upperBound uint64) iter.Seq[uint64]
```

## Testing

- `go test ./...` — table-driven known-π tests, edge cases (`n < 2`, 2, 3),
  determinism gate, CLI end-to-end test, fuzz seed corpus.
- `go test -race ./...` — mandatory for the parallel path.
- `go test -run '^$' -fuzz FuzzCount` — parallel == single-worker ==
  brute-force for N up to ~10^6.
- Oracle sweep: build the vendored primesieve CLI (`make oracle`) and
  `Count` is compared against `primesieve -q N` for π(10^9) plus randomized
  N in [10^8, 10^10]. The test skips with build instructions if the oracle
  binary is absent.

## Project layout

```
parallel_prime/
├── README.md        # this file
├── PLAN.md          # stable design doc
├── CHECKPOINT.md    # rolling resume state
├── Makefile         # build/run/test targets
├── main.go          # CLI: flags, signal handling, output
├── sieve.go         # segmented sieve engine — sequential core
├── parallel.go      # parallel orchestration + Count/Generate API
├── *_test.go        # unit, concurrency, CLI, and oracle tests
├── testdata/fuzz/   # FuzzCount seed corpus
└── primesieve/      # vendored C++ library — test oracle only, untouched
```
