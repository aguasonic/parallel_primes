package main

import (
	"fmt"
	"slices"
	"testing"
)

// Known π values gate the benchmarks: every iteration must reproduce them,
// so a perf-regressing change that also breaks correctness fails loudly.
// Both values are cross-checked by the primesieve oracle test.
const (
	piAt1e8 uint64 = 5_761_455  // π(10^8)
	piAt1e9 uint64 = 50_847_534 // π(10^9)
)

// countBenchmark sieves up to upperBound with countParallel using the given
// segment size and worker count, verifying the result on every iteration.
func countBenchmark(bench *testing.B, upperBound, wantCount, segmentBits uint64, workers int) {
	for bench.Loop() {
		count, err := countParallel(bench.Context(), upperBound, segmentBits, workers)
		if err != nil {
			bench.Fatalf("countParallel(%d, segmentBits=%d, workers=%d) returned error: %v", upperBound, segmentBits, workers, err)
		}
		if count != wantCount {
			bench.Fatalf("countParallel(%d, segmentBits=%d, workers=%d) = %d, want %d", upperBound, segmentBits, workers, count, wantCount)
		}
	}
}

// BenchmarkCount1e8 is the headline throughput gate: count primes up to
// 10^8 with the default segment size and one worker per core.
func BenchmarkCount1e8(bench *testing.B) {
	countBenchmark(bench, 100_000_000, piAt1e8, defaultSegmentBits, workerCount())
}

// BenchmarkCount1e9 is the headline throughput gate: count primes up to
// 10^9 with the default segment size and one worker per core.
func BenchmarkCount1e9(bench *testing.B) {
	countBenchmark(bench, 1_000_000_000, piAt1e9, defaultSegmentBits, workerCount())
}

// BenchmarkCount1e9SingleWorker quantifies the parallel speedup: the same
// 10^9 count pinned to one worker. Compare against BenchmarkCount1e9.
func BenchmarkCount1e9SingleWorker(bench *testing.B) {
	countBenchmark(bench, 1_000_000_000, piAt1e9, defaultSegmentBits, 1)
}

// piAt1e10 is π(10^10), cross-checked by the primesieve oracle.
const piAt1e10 uint64 = 455_052_511

// BenchmarkSegmentSweep1e10 probes segment-size sensitivity at a larger
// bound, where per-segment base-prime overhead grows with sqrt(N).
func BenchmarkSegmentSweep1e10(bench *testing.B) {
	for segmentBits := range slices.Values([]uint64{1 << 18, 1 << 20, 1 << 22, 1 << 23}) {
		bench.Run(fmt.Sprintf("1e10/segmentBits=%d", segmentBits), func(subBench *testing.B) {
			countBenchmark(subBench, 10_000_000_000, piAt1e10, segmentBits, workerCount())
		})
	}
}

// BenchmarkSegmentSweep measures the count throughput across segment sizes
// (in bits) at both benchmark bounds, to tune defaultSegmentBits against
// data instead of guesswork. Each sub-benchmark name carries its bound and
// segment size, e.g. 1e8/segmentBits=1048576.
func BenchmarkSegmentSweep(bench *testing.B) {
	segmentBitSizes := []uint64{1 << 15, 1 << 16, 1 << 17, 1 << 18, 1 << 19, 1 << 20, 1 << 21, 1 << 22, 1 << 23, 1 << 24, 1 << 25}
	for segmentBits := range slices.Values(segmentBitSizes) {
		bench.Run(fmt.Sprintf("1e8/segmentBits=%d", segmentBits), func(subBench *testing.B) {
			countBenchmark(subBench, 100_000_000, piAt1e8, segmentBits, workerCount())
		})
		bench.Run(fmt.Sprintf("1e9/segmentBits=%d", segmentBits), func(subBench *testing.B) {
			countBenchmark(subBench, 1_000_000_000, piAt1e9, segmentBits, workerCount())
		})
	}
}
