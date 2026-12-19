package main

import (
	"context"
	"iter"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
)

// Count returns the number of primes <= upperBound, sieved in parallel by
// countParallel with one worker per CPU core.
func Count(ctx context.Context, upperBound uint64) (uint64, error) {
	return countParallel(ctx, upperBound, defaultSegmentBits, workerCount())
}

// Generate yields the primes <= upperBound in unspecified order; callers that need
// order sort downstream (slices.Sort). It collects every prime in memory
// before yielding, so it is unsuitable for huge N; Count is the streaming,
// memory-light path.
func Generate(ctx context.Context, upperBound uint64) iter.Seq[uint64] {
	return func(yield func(uint64) bool) {
		primes, err := generatePrimes(ctx, upperBound, defaultSegmentBits, workerCount())
		if err != nil {
			return
		}
		for prime := range slices.Values(primes) {
			if !yield(prime) {
				return
			}
		}
	}
}

// workerOverride pins the worker count when > 0 (set once by the CLI's
// -workers flag); values < 1 mean "auto".
var workerOverride int

// effectiveWorkerCount resolves the worker count: a positive override pins
// it, otherwise the detected core count, at least one. Split out from
// workerCount so the at-least-one fallback is unit-testable without
// mocking NumCPU.
func effectiveWorkerCount(workerOverride, numCPU int) int {
	if workerOverride > 0 {
		return workerOverride
	}
	if numCPU > 0 {
		return numCPU
	}
	return 1
}

// workerCount returns the number of parallel workers: workerOverride if
// set, else the CPU cores detected at runtime, at least one. Tests
// override it by calling countParallel/countParallel-style functions with
// an explicit worker count.
func workerCount() int {
	return effectiveWorkerCount(workerOverride, runtime.NumCPU())
}

// segmentHandler processes one sieved segment: buffer holds the segment's
// sieve results for wheel positions [loPos, hiPos) — one byte per position,
// zero = surviving candidate — and must be consumed before the handler
// returns (the buffer is worker-owned and reused for the next segment).
type segmentHandler func(workerIndex int, buffer []uint8, loPos, hiPos uint64) error

// sieveSegments sieves wheel positions 1..candidateCount(upperBound)-1 in segments
// of segmentBits positions (one buffer byte each) across workers goroutines, invoking handle for every
// segment, and returns the count of the wheel's base primes (2, 3, 5) <= upperBound.
// Workers dynamically claim segments through an atomic index, each owns one
// segment buffer, and every worker checks ctx.Err() between segments.
// Workers with nothing left to claim exit when the queue drains, so
// workers > segments is safe. A workers value < 1 is clamped to 1: zero
// workers would skip sieving entirely and silently return only the base
// primes.
func sieveSegments(ctx context.Context, upperBound, segmentBits uint64, workers int, handle segmentHandler) (uint64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if upperBound < 2 {
		return 0, nil
	}
	if workers < 1 {
		workers = 1
	}

	// 2, 3, 5 are the wheel's base primes; they are not wheel candidates.
	baseCount := uint64(1) // upperBound >= 2, so 2 is always counted
	if upperBound >= 3 {
		baseCount++
	}
	if upperBound >= 5 {
		baseCount++
	}

	// Wheel position 0 is the value 1 (not prime); positions
	// 1..candidateCount(upperBound)-1 are the candidate values 7..upperBound.
	totalPositions := candidateCount(upperBound)
	if totalPositions <= 1 {
		return baseCount, nil
	}

	var basePrimes []basePrimeInfo
	if limit := isqrt(upperBound); limit >= 7 {
		basePrimes = basePrimesUpTo(limit)
	}

	// Segment i covers positions [1+i*segmentBits, ...), so segmentCount
	// is the number of segments covering positions 1..totalPositions-1.
	segmentCount := (totalPositions - 1 + segmentBits - 1) / segmentBits
	var nextSegment atomic.Uint64

	var errMu sync.Mutex
	var runErr error
	var waitGroup sync.WaitGroup
	for workerIndex := range workers {
		waitGroup.Go(func() {
			// Each worker owns its segment buffer; the only shared state
			// is the atomic segment index.
			buffer := make([]uint8, segmentBits)
			for {
				if err := ctx.Err(); err != nil {
					errMu.Lock()
					if runErr == nil {
						runErr = err
					}
					errMu.Unlock()
					return
				}
				segmentIndex := nextSegment.Add(1) - 1
				if segmentIndex >= segmentCount {
					break
				}
				loPos := 1 + segmentIndex*segmentBits
				hiPos := min(loPos+segmentBits, totalPositions)
				markSegment(buffer[:hiPos-loPos], loPos, hiPos, basePrimes)
				if err := handle(workerIndex, buffer[:hiPos-loPos], loPos, hiPos); err != nil {
					errMu.Lock()
					if runErr == nil {
						runErr = err
					}
					errMu.Unlock()
					return
				}
			}
		})
	}
	waitGroup.Wait()
	// Safe without errMu: waitGroup.Wait() happens after every worker's write.
	if runErr != nil {
		return 0, runErr
	}
	return baseCount, nil
}

// countParallel counts primes <= upperBound with the segmented wheel sieve spread
// over workers goroutines; each worker keeps its own local counter, summed
// at the end.
func countParallel(ctx context.Context, upperBound, segmentBits uint64, workers int) (uint64, error) {
	// Clamp before sizing per-worker state: sieveSegments requires at
	// least one worker (and clamps internally).
	if workers < 1 {
		workers = 1
	}
	workerTotals := make([]uint64, workers)
	baseCount, err := sieveSegments(ctx, upperBound, segmentBits, workers, func(workerIndex int, buffer []uint8, loPos, hiPos uint64) error {
		workerTotals[workerIndex] += countUnmarkedBytes(buffer)
		return nil
	})
	if err != nil {
		return 0, err
	}
	var candidateTotal uint64
	for total := range slices.Values(workerTotals) {
		candidateTotal += total
	}
	return baseCount + candidateTotal, nil
}

// generatePrimes collects the primes <= upperBound with the segmented wheel sieve
// spread over workers goroutines; each worker appends to its own slice,
// concatenated at the end. Order is unspecified.
func generatePrimes(ctx context.Context, upperBound, segmentBits uint64, workers int) ([]uint64, error) {
	// Clamp before sizing per-worker state: sieveSegments requires at
	// least one worker (and clamps internally).
	if workers < 1 {
		workers = 1
	}
	workerPrimes := make([][]uint64, workers)
	baseCount, err := sieveSegments(ctx, upperBound, segmentBits, workers, func(workerIndex int, buffer []uint8, loPos uint64, hiPos uint64) error {
		for position, mark := range buffer {
			if mark == 0 {
				workerPrimes[workerIndex] = append(workerPrimes[workerIndex], wheelPositionValue(loPos+uint64(position)))
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	primes := make([]uint64, 0, baseCount)
	if upperBound >= 2 {
		primes = append(primes, 2)
	}
	if upperBound >= 3 {
		primes = append(primes, 3)
	}
	if upperBound >= 5 {
		primes = append(primes, 5)
	}
	for workerList := range slices.Values(workerPrimes) {
		primes = append(primes, workerList...)
	}
	return primes, nil
}
