package main

import (
	"math"
	"slices"
)

const (
	wheelSize     = 30
	wheelSlots    = 8
	wheelSlotNone = 8 // sentinel in wheelSlot: residue not coprime to 30

	// defaultSegmentBits is one byte per candidate wheel position: 128 KiB
	// of sieve per segment (2^17 positions). Tuned by
	// BenchmarkSegmentSweepSum on an Apple M5 Max (18 cores): it beats the
	// old bit-packed engine at N=10^8..10^10 and stays within ~5% of the
	// per-bound optimum; see CHECKPOINT.md "Step 9" for the sweep data.
	// The name is legacy — the value counts positions (bytes) per segment,
	// not bits.
	defaultSegmentBits = 1 << 17
)

// wheelResidues are the residues mod 30 coprime to 30, in ascending order.
var wheelResidues = [wheelSlots]uint64{1, 7, 11, 13, 17, 19, 23, 29}

var (
	// wheelGaps[j] = distance from wheelResidues[j] to the next wheel residue.
	wheelGaps [wheelSlots]uint64
	// wheelSlot[remainder] = slot index of remainder, or wheelSlotNone.
	wheelSlot [wheelSize]uint8
	// candidatesLE[remainder] = number of wheel residues <= remainder.
	candidatesLE [wheelSize]uint64
	// nextCandidateGap[remainder] = distance to the next wheel residue >= remainder.
	nextCandidateGap [wheelSize]uint64
)

func init() {
	count := uint64(0)
	for remainder := range wheelSize {
		var slot uint8 = wheelSlotNone
		for slotIndex := range wheelResidues {
			if wheelResidues[slotIndex] == uint64(remainder) {
				slot = uint8(slotIndex)
				break
			}
		}
		wheelSlot[remainder] = slot
		if slot != wheelSlotNone {
			count++
		}
		candidatesLE[remainder] = count
	}
	for slotIndex := range wheelResidues {
		next := wheelResidues[(slotIndex+1)%wheelSlots]
		if next <= wheelResidues[slotIndex] {
			next += wheelSize
		}
		wheelGaps[slotIndex] = next - wheelResidues[slotIndex]
	}
	for remainder := range wheelSize {
		gap := 0
		for wheelSlot[(remainder+gap)%wheelSize] == wheelSlotNone {
			gap++
		}
		nextCandidateGap[remainder] = uint64(gap)
	}
}

// isqrt returns floor(sqrt(value)) exactly for every uint64 value. The
// float64 seed is within one of the true root; both correction loops compare
// with division so they stay overflow-free near 2^64.
func isqrt(value uint64) uint64 {
	root := uint64(math.Sqrt(float64(value)))
	for root > 0 && root > value/root {
		root--
	}
	for root+1 <= value/(root+1) {
		root++
	}
	return root
}

// isPalindromic reports whether value reads the same left-to-right and
// right-to-left in base 10. It compares digits from both ends by repeated
// division, so it never overflows: reversing a 20-digit uint64 can exceed
// 2^64, and this algorithm never constructs the reversal.
func isPalindromic(value uint64) bool {
	if value < 10 {
		return true
	}
	// highestPower = 10^(digitCount-1), the place value of the leading digit.
	highestPower := uint64(1)
	for value/highestPower >= 10 {
		highestPower *= 10
	}
	for value > 0 {
		leadingDigit := value / highestPower
		trailingDigit := value % 10
		if leadingDigit != trailingDigit {
			return false
		}
		// Strip both ends and shrink the window by two digits.
		value = (value % highestPower) / 10
		highestPower /= 100
	}
	return true
}

// sieveSegment marks composites among the wheel positions [loPos, hiPos) in
// buffer — one byte per position, exactly (hiPos-loPos) bytes — and returns
// the number of surviving candidates. The buffer is reused across segments:
// it is re-primed to all-zero at entry. It takes only its own inputs, so any
// worker can call it with its own worker-owned buffer (see countParallel).
func sieveSegment(buffer []uint8, loPos, hiPos uint64, basePrimes []basePrimeInfo) uint64 {
	markSegment(buffer, loPos, hiPos, basePrimes)
	return countUnmarkedBytes(buffer)
}

// markSegment primes buffer (one byte per wheel position in [loPos, hiPos))
// to zero — still a candidate — and sets every composite position to one.
// The inverted polarity makes priming a memset (clear), and byte granularity
// needs no tail handling: callers slice the buffer to exactly
// (hiPos-loPos) bytes. sieveSegments calls it directly so the count and
// generate handlers can walk the buffer themselves.
func markSegment(buffer []uint8, loPos, hiPos uint64, basePrimes []basePrimeInfo) {
	clear(buffer)
	for primeIndex := range basePrimes {
		basePrime := &basePrimes[primeIndex]
		startPos, multiplierSlot, okay := firstCandidateMultiplePos(basePrime.prime, loPos)
		if !okay {
			continue
		}
		// Step through candidate-multiples of the prime in position space.
		// cycleDeltas is indexed by the multiplier's wheel slot, which
		// advances by one per step independently of the position arithmetic,
		// so the table load stays off the position update's dependency chain
		// and the loop never takes a modulo. Byte marking replaces the old
		// bit-level shift+mask read-modify-write with a single independent
		// store per composite.
		for position := startPos; position < hiPos; multiplierSlot = (multiplierSlot + 1) & (wheelSlots - 1) {
			buffer[position-loPos] = 1
			position += basePrime.cycleDeltas[multiplierSlot]
		}
	}
}

// countUnmarkedBytes counts the zero bytes in buffer — the candidates that
// survived marking, i.e. the primes. Marking stores idempotent single-byte
// values, so every byte is exactly 0 (prime) or 1 (composite) and the byte
// sum is the composite count; this keeps the count loop branchless.
func countUnmarkedBytes(buffer []uint8) uint64 {
	var compositeTotal uint64
	for mark := range slices.Values(buffer) {
		compositeTotal += uint64(mark)
	}
	return uint64(len(buffer)) - compositeTotal
}

// basePrimeInfo is the precomputed metadata a base prime needs to mark its
// candidate-multiples in wheel-position space.
type basePrimeInfo struct {
	prime uint64
	// cycleDeltas[j] = position delta between consecutive candidate-multiples
	// of the prime while the current multiple's multiplier t sits in wheel
	// slot j (t ≡ wheelResidues[j] mod 30). Each step to the next candidate
	// multiplier advances t by one slot, so the deltas repeat with period 8.
	cycleDeltas [wheelSlots]uint64
}

// newBasePrimeInfo precomputes the position-delta table for prime.
func newBasePrimeInfo(prime uint64) basePrimeInfo {
	var info basePrimeInfo
	info.prime = prime
	for slotIndex := range wheelResidues {
		// A multiple m = prime*t of prime is a wheel candidate exactly when
		// t is. With t = 30k + r, m = 30*(prime*k) + prime*r, so m's
		// residue and slot depend only on prime and r, not on k.
		residueTerm := prime * wheelResidues[slotIndex]
		multipleResidue := residueTerm % wheelSize
		slot := wheelSlot[multipleResidue]
		// The next candidate t' = t + wheelGaps[slotIndex] gives
		// m' = m + prime*wheelGaps[slotIndex]; the position delta is
		// independent of the block k. Store it under t's slot
		// (slotIndex): each step advances t by one slot, so the deltas
		// form the fixed cycle sieveSegment's inner loop walks.
		gapTerm := prime * wheelGaps[slotIndex]
		combined := multipleResidue + gapTerm%wheelSize
		carry := combined / wheelSize
		nextSlot := wheelSlot[combined%wheelSize]
		info.cycleDeltas[slotIndex] = wheelSlots*(gapTerm/wheelSize+carry) + uint64(nextSlot) - uint64(slot)
	}
	return info
}

// basePrimesUpTo returns the primes in [7, limit] with precomputed
// wheel-position metadata, ready for sieveSegment.
func basePrimesUpTo(limit uint64) []basePrimeInfo {
	if limit < 7 {
		return nil
	}
	composite := make([]bool, limit+1)
	for candidate := uint64(2); candidate*candidate <= limit; candidate++ {
		for multiple := candidate * candidate; multiple <= limit; multiple += candidate {
			composite[multiple] = true
		}
	}
	basePrimes := make([]basePrimeInfo, 0, limit/wheelSize)
	for prime := uint64(7); prime <= limit; prime++ {
		if !composite[prime] {
			basePrimes = append(basePrimes, newBasePrimeInfo(prime))
		}
	}
	return basePrimes
}

// wheelPositionValue returns the value encoded by wheel position pos.
func wheelPositionValue(pos uint64) uint64 {
	return wheelSize*(pos>>3) + wheelResidues[pos&(wheelSlots-1)]
}

// candidateCount returns the number of wheel candidates (numbers coprime to
// 30) in [1, upperBound].
func candidateCount(upperBound uint64) uint64 {
	return wheelSlots*(upperBound/wheelSize) + candidatesLE[upperBound%wheelSize]
}

// firstCandidateMultiplePos returns the wheel position of the smallest
// multiple of prime that is a wheel candidate and >= max(prime*prime,
// value(loPos)), plus the wheel slot of that multiple's multiplier (the
// cycleDeltas index for the first marking step). It returns okay=false if
// prime*candidateMultiplier would overflow uint64; callers additionally
// skip the result when its position is beyond the segment.
func firstCandidateMultiplePos(prime, loPos uint64) (uint64, uint8, bool) {
	loValue := wheelSize*(loPos/wheelSlots) + wheelResidues[loPos%wheelSlots]
	startValue := prime * prime
	if loValue > startValue {
		startValue = loValue
	}
	// initialMultiplier: smallest multiplier with
	// prime*initialMultiplier >= startValue, rounded up; overflow-free.
	initialMultiplier := (startValue-1)/prime + 1
	// Advance initialMultiplier to the next wheel candidate.
	candidateMultiplier := initialMultiplier + nextCandidateGap[initialMultiplier%wheelSize]
	// prime*candidateMultiplier would overflow uint64.
	if candidateMultiplier > (^uint64(0) / prime) {
		return 0, 0, false
	}
	multiplierSlot := wheelSlot[candidateMultiplier%wheelSize]
	multiple := prime * candidateMultiplier
	return (multiple/wheelSize)*wheelSlots + uint64(wheelSlot[multiple%wheelSize]), multiplierSlot, true
}
