// Command parallel_prime counts and generates prime numbers in parallel,
// using as many workers as there are available CPU cores (detected at runtime).
//
// See PLAN.md for the design and CHECKPOINT.md for current progress.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"syscall"
	"time"
)

func main() {
	workers := flag.Int("workers", 0, "sieve worker count (default: runtime.NumCPU())")
	printPrimes := flag.Bool("print", false, "print all primes up to N, sorted (memory-heavy for huge N)")
	palindromicPrimes := flag.Bool("palindromic", false, "print only palindromic primes (same digits both ways), sorted (implies listing)")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "Usage: parallel_prime [-workers N] [-print] [-palindromic] N")
		fmt.Fprintln(flag.CommandLine.Output())
		fmt.Fprintln(flag.CommandLine.Output(), "Counts the primes up to N with a parallel segmented sieve;")
		fmt.Fprintln(flag.CommandLine.Output(), "with -print it prints them sorted instead of only the count;")
		fmt.Fprintln(flag.CommandLine.Output(), "with -palindromic it prints only the palindromic ones, sorted.")
		fmt.Fprintln(flag.CommandLine.Output(), "N is parsed as uint64; the maximum is 18446744073709551615 (2^64-1).")
		flag.PrintDefaults()
	}
	flag.Parse()

	if *workers < 0 {
		fmt.Fprintln(os.Stderr, "error: -workers must be >= 0")
		os.Exit(2)
	}
	if len(flag.Args()) != 1 {
		flag.Usage()
		os.Exit(2)
	}
	upperBound, err := strconv.ParseUint(flag.Arg(0), 10, 64)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: invalid N %q\n", flag.Arg(0))
		os.Exit(2)
	}
	workerOverride = *workers

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, upperBound, *printPrimes, *palindromicPrimes); err != nil {
		if errors.Is(err, context.Canceled) {
			fmt.Fprintln(os.Stderr, "interrupted")
		} else {
			fmt.Fprintln(os.Stderr, "error:", err)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, upperBound uint64, printPrimes, palindromicPrimes bool) error {
	start := time.Now()
	if printPrimes || palindromicPrimes {
		if upperBound >= 1_000_000_000 {
			fmt.Fprintf(os.Stderr, "warning: listing primes holds them all in memory; N=%d may need several GB\n", upperBound)
		}
		primes := slices.Collect(Generate(ctx, upperBound))
		if err := ctx.Err(); err != nil {
			return err
		}
		if palindromicPrimes {
			primes = slices.DeleteFunc(primes, func(prime uint64) bool {
				return !isPalindromic(prime)
			})
		}
		slices.Sort(primes)
		for prime := range slices.Values(primes) {
			fmt.Fprintln(os.Stdout, prime)
		}
		if palindromicPrimes {
			fmt.Fprintf(os.Stderr, "palindromic pi(%d) = %d in %v\n", upperBound, len(primes), time.Since(start).Round(time.Microsecond))
		} else {
			fmt.Fprintf(os.Stderr, "pi(%d) = %d primes in %v\n", upperBound, len(primes), time.Since(start).Round(time.Microsecond))
		}
		return nil
	}

	count, err := Count(ctx, upperBound)
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, count)
	fmt.Fprintf(os.Stderr, "pi(%d) = %d in %v (%d workers)\n", upperBound, count, time.Since(start).Round(time.Microsecond), workerCount())
	return nil
}
