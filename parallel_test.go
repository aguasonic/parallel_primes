package main

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

// TestParallelDeterminism is the determinism gate from PLAN.md: for every
// (upperBound, segmentBits) pair, 1-worker, 2-worker, and NumCPU-worker runs must all
// return the same π as the known values. Tiny segment counts force many
// segments so the dynamic claim path is exercised.
func TestParallelDeterminism(tRunner *testing.T) {
	tests := []struct {
		upperBound uint64
		want       uint64
		sizes      []uint64
	}{
		{upperBound: 1000, want: 168, sizes: []uint64{1, 7, 64, 65, 4096}},
		{upperBound: 100_000, want: 9592, sizes: []uint64{1, 64, 65, 1000}},
		{upperBound: 1_000_000, want: 78_498, sizes: []uint64{64, 65, 1000}},
	}
	workerCounts := []int{1, 2, runtime.NumCPU()}
	for test := range slices.Values(tests) {
		for segmentBits := range slices.Values(test.sizes) {
			tRunner.Run(fmt.Sprintf("n=%d/segmentBits=%d", test.upperBound, segmentBits), func(tRunner *testing.T) {
				for workers := range slices.Values(workerCounts) {
					got, err := countParallel(tRunner.Context(), test.upperBound, segmentBits, workers)
					if err != nil {
						tRunner.Fatalf("countParallel(%d, %d, workers=%d) returned error: %v", test.upperBound, segmentBits, workers, err)
					}
					if got != test.want {
						tRunner.Errorf("countParallel(%d, segmentBits=%d, workers=%d) = %d, want %d", test.upperBound, segmentBits, workers, got, test.want)
					}
				}
			})
		}
	}
}

// TestParallelWorkersExceedSegments covers the PLAN.md edge case "workers >
// segments": idle workers must exit when the queue drains.
func TestParallelWorkersExceedSegments(tRunner *testing.T) {
	// upperBound=1000 with 4096-bit segments is a single segment; 64 workers means
	// 63 of them exit immediately.
	const want = 168
	for workers := range slices.Values([]int{2, 64, 2*runtime.NumCPU() + 1}) {
		tRunner.Run(fmt.Sprintf("workers=%d", workers), func(tRunner *testing.T) {
			got, err := countParallel(tRunner.Context(), 1000, 4096, workers)
			if err != nil {
				tRunner.Fatalf("countParallel(1000, 4096, workers=%d) returned error: %v", workers, err)
			}
			if got != want {
				tRunner.Errorf("countParallel(1000, 4096, workers=%d) = %d, want %d", workers, got, want)
			}
		})
	}
}

// TestGenerate verifies the unordered Generate API: sorted output must be
// exactly the primes <= upperBound, including the base-prime edge cases.
func TestGenerate(tRunner *testing.T) {
	tests := []struct {
		upperBound uint64
		want       []uint64
	}{
		{upperBound: 0, want: nil},
		{upperBound: 1, want: nil},
		{upperBound: 2, want: []uint64{2}},
		{upperBound: 6, want: []uint64{2, 3, 5}},
		{upperBound: 10, want: []uint64{2, 3, 5, 7}},
		{upperBound: 100, want: []uint64{2, 3, 5, 7, 11, 13, 17, 19, 23, 29, 31, 37, 41, 43, 47, 53, 59, 61, 67, 71, 73, 79, 83, 89, 97}},
	}
	for test := range slices.Values(tests) {
		tRunner.Run(fmt.Sprintf("n=%d", test.upperBound), func(tRunner *testing.T) {
			got := slices.Collect(Generate(tRunner.Context(), test.upperBound))
			slices.Sort(got)
			if !slices.Equal(got, test.want) {
				tRunner.Errorf("Generate(%d) sorted = %v, want %v", test.upperBound, got, test.want)
			}
		})
	}
}

// TestGenerateCanceledContext covers Generate's error path: a canceled
// context must yield an empty sequence (errors surface as "no primes"; the
// caller distinguishes them via its own ctx).
func TestGenerateCanceledContext(tRunner *testing.T) {
	ctx, cancel := context.WithCancel(tRunner.Context())
	cancel()
	if got := slices.Collect(Generate(ctx, 100)); len(got) != 0 {
		tRunner.Errorf("Generate with canceled context yielded %d primes, want 0", len(got))
	}
}

// TestGenerateEarlyBreak covers the consumer-driven break path: stopping
// early must end the iterator cleanly after exactly the primes consumed.
func TestGenerateEarlyBreak(tRunner *testing.T) {
	const take = 3
	var got []uint64
	for prime := range Generate(tRunner.Context(), 100) {
		got = append(got, prime)
		if len(got) == take {
			break
		}
	}
	if len(got) != take {
		tRunner.Fatalf("Generate yielded %d primes before break, want %d", len(got), take)
	}
}

// TestSieveSegmentsHandlerError verifies a handler error is recorded and
// returned by the driver.
func TestSieveSegmentsHandlerError(tRunner *testing.T) {
	wantErr := errors.New("handler boom")
	baseCount, err := sieveSegments(tRunner.Context(), 1000, 64, 2, func(int, []uint8, uint64, uint64) error {
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		tRunner.Fatalf("sieveSegments with failing handler = %v, want %v", err, wantErr)
	}
	if baseCount != 0 {
		tRunner.Errorf("sieveSegments with failing handler returned baseCount %d, want 0", baseCount)
	}
}

// TestCountWorkerOverride verifies the CLI-style worker override: pinning
// workerOverride changes the worker Count uses without changing the result.
func TestCountWorkerOverride(tRunner *testing.T) {
	tRunner.Cleanup(func() { workerOverride = 0 })
	const want = 9592 // pi(100_000)
	for workers := range slices.Values([]int{1, 3, 2 * runtime.NumCPU()}) {
		workerOverride = workers
		got, err := Count(tRunner.Context(), 100_000)
		if err != nil {
			tRunner.Fatalf("Count with workerOverride=%d returned error: %v", workers, err)
		}
		if got != want {
			tRunner.Errorf("Count with workerOverride=%d = %d, want %d", workers, got, want)
		}
	}
}

// TestEffectiveWorkerCount table-tests the worker-count resolution: a
// positive override pins it, a non-positive override means auto, and a
// non-positive core count still yields at least one worker.
func TestEffectiveWorkerCount(tRunner *testing.T) {
	tests := []struct {
		name     string
		override int
		numCPU   int
		want     int
	}{
		{name: "positive override pins", override: 1, numCPU: 8, want: 1},
		{name: "override exceeds cores", override: 16, numCPU: 8, want: 16},
		{name: "zero override means auto", override: 0, numCPU: 8, want: 8},
		{name: "negative override means auto", override: -1, numCPU: 8, want: 8},
		{name: "zero cores falls back to one", override: 0, numCPU: 0, want: 1},
		{name: "negative cores falls back to one", override: 0, numCPU: -1, want: 1},
	}
	for test := range slices.Values(tests) {
		tRunner.Run(test.name, func(tRunner *testing.T) {
			if got := effectiveWorkerCount(test.override, test.numCPU); got != test.want {
				tRunner.Errorf("effectiveWorkerCount(%d, %d) = %d, want %d", test.override, test.numCPU, got, test.want)
			}
		})
	}
}

// TestWorkerCountNonPositiveOverride pins workerCount's contract: any
// override < 1 means "auto" and resolves to runtime.NumCPU().
func TestWorkerCountNonPositiveOverride(tRunner *testing.T) {
	tRunner.Cleanup(func() { workerOverride = 0 })
	for override := range slices.Values([]int{0, -1}) {
		workerOverride = override
		if got := workerCount(); got != runtime.NumCPU() {
			tRunner.Errorf("workerCount() with override %d = %d, want NumCPU %d", override, got, runtime.NumCPU())
		}
	}
}

// TestWorkersBelowOneClampedToOne covers the accuracy guard: callers that
// pass workers < 1 must get correct results (clamped to a single worker)
// instead of a silent wrong answer (zero workers used to skip sieving
// entirely) or a panic (negative used to break make).
func TestWorkersBelowOneClampedToOne(tRunner *testing.T) {
	const want1000 = 168 // pi(1000)
	want30 := []uint64{2, 3, 5, 7, 11, 13, 17, 19, 23, 29}

	tRunner.Run("countParallel workers=0", func(tRunner *testing.T) {
		got, err := countParallel(tRunner.Context(), 1000, defaultSegmentBits, 0)
		if err != nil {
			tRunner.Fatalf("countParallel with workers=0 returned error: %v", err)
		}
		if got != want1000 {
			tRunner.Errorf("countParallel with workers=0 = %d, want %d", got, want1000)
		}
	})
	tRunner.Run("countParallel workers=-1", func(tRunner *testing.T) {
		got, err := countParallel(tRunner.Context(), 1000, defaultSegmentBits, -1)
		if err != nil {
			tRunner.Fatalf("countParallel with workers=-1 returned error: %v", err)
		}
		if got != want1000 {
			tRunner.Errorf("countParallel with workers=-1 = %d, want %d", got, want1000)
		}
	})
	tRunner.Run("generatePrimes workers=0", func(tRunner *testing.T) {
		primes, err := generatePrimes(tRunner.Context(), 30, defaultSegmentBits, 0)
		if err != nil {
			tRunner.Fatalf("generatePrimes with workers=0 returned error: %v", err)
		}
		slices.Sort(primes)
		if !slices.Equal(primes, want30) {
			tRunner.Errorf("generatePrimes(30) with workers=0 sorted = %v, want %v", primes, want30)
		}
	})
	tRunner.Run("generatePrimes workers=-3", func(tRunner *testing.T) {
		primes, err := generatePrimes(tRunner.Context(), 30, defaultSegmentBits, -3)
		if err != nil {
			tRunner.Fatalf("generatePrimes with workers=-3 returned error: %v", err)
		}
		slices.Sort(primes)
		if !slices.Equal(primes, want30) {
			tRunner.Errorf("generatePrimes(30) with workers=-3 sorted = %v, want %v", primes, want30)
		}
	})
	tRunner.Run("sieveSegments workers=0", func(tRunner *testing.T) {
		// upperBound=1000: baseCount 3 (2, 3, 5) plus 165 sieved candidates.
		var candidateTotal atomic.Uint64
		baseCount, err := sieveSegments(tRunner.Context(), 1000, 64, 0, func(workerIndex int, buffer []uint8, loPos, hiPos uint64) error {
			candidateTotal.Add(countUnmarkedBytes(buffer))
			return nil
		})
		if err != nil {
			tRunner.Fatalf("sieveSegments with workers=0 returned error: %v", err)
		}
		if baseCount != 3 {
			tRunner.Errorf("sieveSegments with workers=0 baseCount = %d, want 3", baseCount)
		}
		if candidateTotal.Load() != 165 {
			tRunner.Errorf("sieveSegments with workers=0 candidate total = %d, want 165", candidateTotal.Load())
		}
	})
}

// FuzzCount is the PLAN.md native-fuzzing accuracy gate: for N up to ~10^6
// the parallel Count, a single-worker Count, and the brute-force reference
// sieve must all agree. Inputs above the cap are skipped (the O(upperBound)
// reference is infeasible beyond it). Seed corpus files in
// testdata/fuzz make plain `go test` exercise the target too.
func FuzzCount(fuzzTarget *testing.F) {
	for seed := range slices.Values([]uint64{0, 1, 2, 3, 4, 10, 100, 1_000, 12_345, 100_000, 1_000_000}) {
		fuzzTarget.Add(seed)
	}
	const fuzzCap = 1_000_000
	fuzzTarget.Fuzz(func(tRunner *testing.T, upperBound uint64) {
		if upperBound > fuzzCap {
			tRunner.Skip()
		}
		want := referencePi(upperBound)
		parallel, err := countParallel(tRunner.Context(), upperBound, defaultSegmentBits, runtime.NumCPU())
		if err != nil {
			tRunner.Fatalf("countParallel(%d, NumCPU workers) returned error: %v", upperBound, err)
		}
		if parallel != want {
			tRunner.Fatalf("countParallel(%d, NumCPU workers) = %d, want %d (brute force)", upperBound, parallel, want)
		}
		single, err := countParallel(tRunner.Context(), upperBound, defaultSegmentBits, 1)
		if err != nil {
			tRunner.Fatalf("countParallel(%d, 1 worker) returned error: %v", upperBound, err)
		}
		if single != want {
			tRunner.Fatalf("countParallel(%d, 1 worker) = %d, want %d (brute force)", upperBound, single, want)
		}
	})
}

// TestParallelCanceledMidSieve verifies a worker observes a context
// cancellation between segments and the call fails fast with the context
// error instead of running to completion.
func TestParallelCanceledMidSieve(tRunner *testing.T) {
	ctx, cancel := context.WithCancel(tRunner.Context())
	defer cancel()

	// One worker with tiny segments over upperBound=5*10^7 runs for far longer than
	// the 25 ms before cancellation, so the cancel is guaranteed to land
	// between segments.
	result := make(chan error, 1)
	go func() {
		count, err := countParallel(ctx, 50_000_000, 64, 1)
		if err == nil {
			err = fmt.Errorf("countParallel unexpectedly succeeded with count %d", count)
		}
		result <- err
	}()

	time.Sleep(25 * time.Millisecond)
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) {
		tRunner.Fatalf("countParallel mid-sieve error = %v, want context.Canceled", err)
	}
}
