package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// palindromicPrimesUnder1000 is the DoD anchor: the 20 palindromic primes
// below 1000, one per line, in ascending order.
const palindromicPrimesUnder1000 = "2\n3\n5\n7\n11\n101\n131\n151\n181\n191\n313\n353\n373\n383\n727\n757\n787\n797\n919\n929\n"

// TestCLI exercises the user-facing interface end-to-end: it builds the
// binary once and checks count output, the -workers flag, -print sorting,
// and the usage/error exit codes. The SIGINT "interrupted" path is not
// automated here (it was verified manually in step 5).
func TestCLI(tRunner *testing.T) {
	binary := filepath.Join(tRunner.TempDir(), "parallel_prime")
	build := exec.Command("go", "build", "-o", binary, ".")
	if out, err := build.CombinedOutput(); err != nil {
		tRunner.Fatalf("building binary for CLI test: %v\n%s", err, out)
	}

	tests := []struct {
		name          string
		args          []string
		wantStdout    string
		wantErrSubstr string
		wantExit      int
	}{
		{name: "count", args: []string{"1000"}, wantStdout: "168\n"},
		{name: "count with -workers 1", args: []string{"-workers", "1", "1000"}, wantStdout: "168\n"},
		{name: "print sorted", args: []string{"-print", "30"}, wantStdout: "2\n3\n5\n7\n11\n13\n17\n19\n23\n29\n"},
		{name: "palindromic < 1000", args: []string{"-palindromic", "1000"}, wantStdout: palindromicPrimesUnder1000, wantErrSubstr: "palindromic pi(1000) = 20"},
		{name: "palindromic < 10", args: []string{"-palindromic", "10"}, wantStdout: "2\n3\n5\n7\n"},
		{name: "palindromic < 1", args: []string{"-palindromic", "1"}, wantStdout: ""},
		{name: "palindromic with -workers 1", args: []string{"-palindromic", "-workers", "1", "1000"}, wantStdout: palindromicPrimesUnder1000},
		{name: "palindromic with -print", args: []string{"-palindromic", "-print", "1000"}, wantStdout: palindromicPrimesUnder1000},
		{name: "no args", wantExit: 2, wantErrSubstr: "Usage"},
		{name: "bad N", args: []string{"abc"}, wantExit: 2, wantErrSubstr: "invalid N"},
		// MaxUint64+1 must be rejected by the uint64 parse (documented maximum).
		{name: "N above MaxUint64", args: []string{"18446744073709551616"}, wantExit: 2, wantErrSubstr: "invalid N"},
		{name: "negative workers", args: []string{"-workers=-1", "10"}, wantExit: 2, wantErrSubstr: "-workers must be >= 0"},
	}
	for test := range slices.Values(tests) {
		tRunner.Run(test.name, func(tRunner *testing.T) {
			ctx, cancel := context.WithTimeout(tRunner.Context(), 60*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, binary, test.args...)
			var stdout, stderr strings.Builder
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				exitErr, okay := err.(*exec.ExitError)
				if !okay {
					tRunner.Fatalf("running %v: %v", test.args, err)
				}
				if exitCode := exitErr.ExitCode(); exitCode != test.wantExit {
					tRunner.Errorf("exit code = %d, want %d (stderr: %s)", exitCode, test.wantExit, stderr.String())
				}
			} else if test.wantExit != 0 {
				tRunner.Errorf("exit code = 0, want %d", test.wantExit)
			}
			if stdout.String() != test.wantStdout {
				tRunner.Errorf("stdout = %q, want %q", stdout.String(), test.wantStdout)
			}
			if test.wantErrSubstr != "" && !strings.Contains(stderr.String(), test.wantErrSubstr) {
				tRunner.Errorf("stderr = %q, want substring %q", stderr.String(), test.wantErrSubstr)
			}
		})
	}
}
