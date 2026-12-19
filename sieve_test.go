package main

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"testing"
)

func TestCount(tRunner *testing.T) {
	tests := []struct {
		name       string
		upperBound uint64
		want       uint64
	}{
		{name: "n=0", upperBound: 0, want: 0},
		{name: "n=1", upperBound: 1, want: 0},
		{name: "n=2", upperBound: 2, want: 1},
		{name: "n=3", upperBound: 3, want: 2},
		{name: "n=4", upperBound: 4, want: 2},
		{name: "pi(10)", upperBound: 10, want: 4},
		{name: "pi(25)", upperBound: 25, want: 9},
		{name: "pi(49)", upperBound: 49, want: 15},
		{name: "pi(100)", upperBound: 100, want: 25},
		{name: "pi(1000)", upperBound: 1000, want: 168},
		{name: "pi(10^6)", upperBound: 1_000_000, want: 78_498},
	}
	for test := range slices.Values(tests) {
		tRunner.Run(test.name, func(tRunner *testing.T) {
			got, err := Count(tRunner.Context(), test.upperBound)
			if err != nil {
				tRunner.Fatalf("Count(%d) returned error: %v", test.upperBound, err)
			}
			if got != test.want {
				tRunner.Errorf("Count(%d) = %d, want %d", test.upperBound, got, test.want)
			}
		})
	}
}

func TestIsqrt(tRunner *testing.T) {
	tests := []struct {
		name       string
		upperBound uint64
		want       uint64
	}{
		{name: "n=0", upperBound: 0, want: 0},
		{name: "n=1", upperBound: 1, want: 1},
		{name: "n=2", upperBound: 2, want: 1},
		{name: "n=3", upperBound: 3, want: 1},
		{name: "n=4", upperBound: 4, want: 2},
		{name: "n=8", upperBound: 8, want: 2},
		{name: "n=9", upperBound: 9, want: 3},
		{name: "n=15", upperBound: 15, want: 3},
		{name: "n=16", upperBound: 16, want: 4},
		{name: "n=24", upperBound: 24, want: 4},
		{name: "n=25", upperBound: 25, want: 5},
		{name: "n=48", upperBound: 48, want: 6},
		{name: "n=49", upperBound: 49, want: 7},
		{name: "n=99", upperBound: 99, want: 9},
		{name: "n=100", upperBound: 100, want: 10},
		{name: "n=10^6", upperBound: 1_000_000, want: 1000},
		// float64(value) rounds up; the seed lands one above the true root.
		{name: "(2^26+1)^2-1", upperBound: 4_503_599_761_588_224, want: 67_108_864},
		{name: "2^52+1", upperBound: 4_503_599_627_370_497, want: 67_108_864},
		// Largest representable square and its successor; isqrt tops out
		// at 2^32-1 because (2^32)^2 = 2^64 overflows uint64.
		{name: "(2^32-1)^2", upperBound: 18_446_744_065_119_617_025, want: 4_294_967_295},
		{name: "(2^32-1)^2+1", upperBound: 18_446_744_065_119_617_026, want: 4_294_967_295},
		{name: "MaxUint64", upperBound: math.MaxUint64, want: 4_294_967_295},
	}
	for test := range slices.Values(tests) {
		tRunner.Run(test.name, func(tRunner *testing.T) {
			if got := isqrt(test.upperBound); got != test.want {
				tRunner.Errorf("isqrt(%d) = %d, want %d", test.upperBound, got, test.want)
			}
		})
	}
}

func TestIsPalindromic(tRunner *testing.T) {
	tests := []struct {
		name  string
		value uint64
		want  bool
	}{
		{name: "value=0", value: 0, want: true},
		{name: "single digit 7", value: 7, want: true},
		{name: "value=10", value: 10, want: false},
		{name: "value=11", value: 11, want: true},
		{name: "value=22", value: 22, want: true},
		{name: "value=101", value: 101, want: true},
		{name: "value=121", value: 121, want: true},
		{name: "value=123", value: 123, want: false},
		{name: "value=1221", value: 1221, want: true},
		{name: "value=1234", value: 1234, want: false},
		{name: "value=12321", value: 12321, want: true},
		{name: "value=99999999999999999", value: 99_999_999_999_999_999, want: true},
		{name: "20-digit palindrome", value: 10_000_000_000_000_000_001, want: true},
		// Reversing this value's digits (20000000000000000001) exceeds
		// MaxUint64, so a reversal-based implementation would overflow;
		// the two-end comparison must report false without wrapping.
		{name: "20-digit reversal would overflow", value: 10_000_000_000_000_000_002, want: false},
		{name: "MaxUint64", value: math.MaxUint64, want: false},
	}
	for test := range slices.Values(tests) {
		tRunner.Run(test.name, func(tRunner *testing.T) {
			if got := isPalindromic(test.value); got != test.want {
				tRunner.Errorf("isPalindromic(%d) = %v, want %v", test.value, got, test.want)
			}
		})
	}
}

func TestCountCanceledContext(tRunner *testing.T) {
	ctx, cancel := context.WithCancel(tRunner.Context())
	cancel()
	if canceledCount, err := Count(ctx, 100); err == nil {
		tRunner.Fatalf("Count with canceled context returned nil error (count %d)", canceledCount)
	}
}

func TestCountSegmentSizes(tRunner *testing.T) {
	// Drive the segmented engine with tiny segments at known π values so
	// every segment-boundary and partial-final-word path is exercised.
	tests := []struct {
		upperBound uint64
		want       uint64
		sizes      []uint64
	}{
		{upperBound: 1000, want: 168, sizes: []uint64{1, 2, 3, 7, 8, 31, 32, 63, 64, 65, 127, 128, 129, 1000, 4096}},
		{upperBound: 100_000, want: 9592, sizes: []uint64{1, 7, 64, 65, 4096, 4_194_304}},
		{upperBound: 1_000_000, want: 78_498, sizes: []uint64{64, 65, 1000, 65_536, 4_194_304}},
	}
	for test := range slices.Values(tests) {
		for segmentBits := range slices.Values(test.sizes) {
			tRunner.Run(fmt.Sprintf("n=%d/segmentBits=%d", test.upperBound, segmentBits), func(tRunner *testing.T) {
				got, err := countParallel(tRunner.Context(), test.upperBound, segmentBits, workerCount())
				if err != nil {
					tRunner.Fatalf("countParallel(%d, %d) returned error: %v", test.upperBound, segmentBits, err)
				}
				if got != test.want {
					tRunner.Errorf("countParallel(%d, segmentBits=%d) = %d, want %d", test.upperBound, segmentBits, got, test.want)
				}
			})
		}
	}
}

// referencePi counts primes <= upperBound with the naive full-sieve algorithm from
// steps 1-2 — an independent oracle for the segmented engine. Only valid
// for upperBound where the O(upperBound) allocation is feasible.
func referencePi(upperBound uint64) uint64 {
	if upperBound < 2 {
		return 0
	}
	composite := make([]bool, upperBound+1)
	var primeCount uint64
	for candidate := uint64(2); candidate <= upperBound; candidate++ {
		if composite[candidate] {
			continue
		}
		primeCount++
		if candidate > upperBound/candidate {
			continue
		}
		for multiple := candidate * candidate; multiple <= upperBound; multiple += candidate {
			composite[multiple] = true
		}
	}
	return primeCount
}

func TestCountBruteForceParity(tRunner *testing.T) {
	tRunner.Run("n=0..300", func(tRunner *testing.T) {
		for upperBound := uint64(0); upperBound <= 300; upperBound++ {
			want := referencePi(upperBound)
			got, err := Count(tRunner.Context(), upperBound)
			if err != nil {
				tRunner.Fatalf("Count(%d) returned error: %v", upperBound, err)
			}
			if got != want {
				tRunner.Fatalf("Count(%d) = %d, want %d (brute force)", upperBound, got, want)
			}
		}
	})
	spread := []uint64{999, 1000, 1001, 12_345, 99_999, 100_000, 100_001, 999_999, 1_000_000, 1_234_567, 2_000_000}
	for upperBound := range slices.Values(spread) {
		tRunner.Run(fmt.Sprintf("n=%d", upperBound), func(tRunner *testing.T) {
			want := referencePi(upperBound)
			got, err := Count(tRunner.Context(), upperBound)
			if err != nil {
				tRunner.Fatalf("Count(%d) returned error: %v", upperBound, err)
			}
			if got != want {
				tRunner.Errorf("Count(%d) = %d, want %d (brute force)", upperBound, got, want)
			}
		})
	}
}

// referencePrimes lists the primes <= upperBound by naive trial division —
// an independent oracle for the palindromic-parity check. Only valid for
// upperBound where the O(upperBound * sqrt) work is feasible.
func referencePrimes(upperBound uint64) []uint64 {
	var primes []uint64
	for candidate := uint64(2); candidate <= upperBound; candidate++ {
		isPrime := true
		for divisor := uint64(2); divisor*divisor <= candidate; divisor++ {
			if candidate%divisor == 0 {
				isPrime = false
				break
			}
		}
		if isPrime {
			primes = append(primes, candidate)
		}
	}
	return primes
}

// referenceIsPalindromeString checks the palindrome property the naive way —
// reverse the decimal digit string — as an independent oracle for
// isPalindromic.
func referenceIsPalindromeString(value uint64) bool {
	digits := strconv.FormatUint(value, 10)
	reversedDigits := []byte(digits)
	slices.Reverse(reversedDigits)
	return string(reversedDigits) == digits
}

// TestIsPalindromicBruteForceParity cross-checks isPalindromic against the
// string-reversal reference over every prime below 100_000, then pins the
// known 20 palindromic primes below 1000 (DoD anchor).
func TestIsPalindromicBruteForceParity(tRunner *testing.T) {
	tRunner.Run("primes < 100_000 vs string reversal", func(tRunner *testing.T) {
		for prime := range slices.Values(referencePrimes(100_000)) {
			if got, want := isPalindromic(prime), referenceIsPalindromeString(prime); got != want {
				tRunner.Fatalf("isPalindromic(%d) = %v, string reference says %v", prime, got, want)
			}
		}
	})
	tRunner.Run("palindromic primes < 1000", func(tRunner *testing.T) {
		want := []uint64{2, 3, 5, 7, 11, 101, 131, 151, 181, 191, 313, 353, 373, 383, 727, 757, 787, 797, 919, 929}
		var got []uint64
		for prime := range slices.Values(referencePrimes(1000)) {
			if isPalindromic(prime) {
				got = append(got, prime)
			}
		}
		if !slices.Equal(got, want) {
			tRunner.Errorf("palindromic primes < 1000 = %v, want %v", got, want)
		}
	})
}

// TestBasePrimesUpTo covers the small-limit early return and the content of
// the base-prime list: exactly the primes in [7, limit].
func TestBasePrimesUpTo(tRunner *testing.T) {
	tests := []struct {
		name  string
		limit uint64
		want  []uint64
	}{
		{name: "limit=0", limit: 0, want: nil},
		{name: "limit=6", limit: 6, want: nil},
		{name: "limit=7", limit: 7, want: []uint64{7}},
		{name: "limit=30", limit: 30, want: []uint64{7, 11, 13, 17, 19, 23, 29}},
	}
	for test := range slices.Values(tests) {
		tRunner.Run(test.name, func(tRunner *testing.T) {
			got := basePrimesUpTo(test.limit)
			if len(got) != len(test.want) {
				tRunner.Fatalf("basePrimesUpTo(%d) = %d entries, want %d", test.limit, len(got), len(test.want))
			}
			for idx, info := range got {
				if info.prime != test.want[idx] {
					tRunner.Errorf("basePrimesUpTo(%d)[%d].prime = %d, want %d", test.limit, idx, info.prime, test.want[idx])
				}
			}
		})
	}
}

// TestFirstCandidateMultiplePos covers the normal case (the first wheel
// candidate multiple of 7 from position 0 is 49) and the overflow guard
// near the top of uint64.
func TestFirstCandidateMultiplePos(tRunner *testing.T) {
	tRunner.Run("normal", func(tRunner *testing.T) {
		pos, multiplierSlot, okay := firstCandidateMultiplePos(7, 0)
		if !okay {
			tRunner.Fatal("firstCandidateMultiplePos(7, 0) reported overflow")
		}
		if value := wheelPositionValue(pos); value != 49 {
			tRunner.Errorf("first candidate multiple position encodes %d, want 49", value)
		}
		// 49 = 7*7: the multiplier is 7, residue 7, wheel slot 1.
		if multiplierSlot != 1 {
			tRunner.Errorf("firstCandidateMultiplePos(7, 0) multiplier slot = %d, want 1", multiplierSlot)
		}
	})
	tRunner.Run("overflow near 2^64", func(tRunner *testing.T) {
		// 2^64-3 is a wheel candidate (13 mod 30) near the top of uint64.
		// For prime 7 the smallest candidate multiplier lands just below
		// MaxUint64/7, and advancing it to the next wheel candidate makes the
		// product overflow uint64, so the guard must reject it.
		value := ^uint64(0) - 2
		loPos := (value/wheelSize)*wheelSlots + uint64(wheelSlot[value%wheelSize])
		if got := wheelPositionValue(loPos); got != value {
			tRunner.Fatalf("test setup: loPos %d encodes %d, want %d", loPos, got, value)
		}
		if pos, overflowSlot, okay := firstCandidateMultiplePos(7, loPos); okay {
			tRunner.Errorf("firstCandidateMultiplePos(7, 2^64-3) = (%d, %d, true), want (0, 0, false) overflow", pos, overflowSlot)
		}
	})
}

// TestSieveSegmentSkipsOverflowingBasePrime covers the skip branch: a base
// prime whose first candidate multiple overflows uint64 is skipped, and all
// candidates in the segment stay unmarked.
func TestSieveSegmentSkipsOverflowingBasePrime(tRunner *testing.T) {
	value := ^uint64(0) - 2 // 2^64-3, a wheel candidate near the top of uint64
	loPos := (value/wheelSize)*wheelSlots + uint64(wheelSlot[value%wheelSize])
	if overflowPosition, overflowSlot, okay := firstCandidateMultiplePos(7, loPos); okay {
		tRunner.Fatalf("test setup: expected firstCandidateMultiplePos(7, ...) to overflow, got position %d slot %d", overflowPosition, overflowSlot)
	}
	buffer := make([]uint8, 9)
	got := sieveSegment(buffer, loPos, loPos+9, []basePrimeInfo{newBasePrimeInfo(7)})
	if got != 9 {
		tRunner.Errorf("sieveSegment = %d unmarked positions, want 9 (candidates untouched)", got)
	}
}

// TestSieveSegmentCountsPrimes pins the byte-marking routine against a known
// π value: sieving wheel positions 1..candidateCount(1000)-1 with the base
// primes up to isqrt(1000) must leave exactly π(1000)-3 = 165 candidates
// (the three base primes 2, 3, 5 are not wheel candidates).
func TestSieveSegmentCountsPrimes(tRunner *testing.T) {
	const upperBound uint64 = 1000
	totalPositions := candidateCount(upperBound)
	buffer := make([]uint8, totalPositions-1)
	basePrimes := basePrimesUpTo(isqrt(upperBound))
	if got := sieveSegment(buffer, 1, totalPositions, basePrimes); got != 165 {
		tRunner.Errorf("sieveSegment up to %d = %d candidates, want 165", upperBound, got)
	}
}
