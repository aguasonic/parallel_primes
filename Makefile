# parallel_prime — usual build/run/test targets.
#
# Variables: UPPER_BOUND (bound for `make run`, default 10^6),
#            FUZZTIME (duration for `make fuzz`, default 25s).

BINARY      := parallel_prime
UPPER_BOUND ?= 1000000
FUZZTIME    ?= 25s

.PHONY: all build run test race fuzz oracle bench fmt vet clean help

all: build

## build: compile the CLI binary into the project root
build:
	go build -o $(BINARY) .

## run: run the CLI up to UPPER_BOUND (e.g. make run UPPER_BOUND=1000000)
run: build
	./$(BINARY) $(UPPER_BOUND)

## test: unit, table-driven, fuzz-seed, and oracle tests (oracle skips if unbuilt)
test:
	go test ./... -count=1

## race: test under the race detector
race:
	go test -race ./... -count=1

## fuzz: native fuzzing campaign for FuzzCount
fuzz:
	go test -run '^$$' -fuzz FuzzCount -fuzztime=$(FUZZTIME)

## bench: run the benchmark suite (results recorded in CHECKPOINT.md steps 7 and 9)
bench:
	go test -run '^$$' -bench . -benchmem

## fmt: gofmt the tree in place
fmt:
	gofmt -w .

## vet: go vet
vet:
	go vet ./...

## clean: remove build artifacts (CLI binary, test binary, oracle build dir)
clean:
	rm -f $(BINARY) $(BINARY).test
	rm -rf primesieve/build

## help: list the available targets
help:
	@grep -E '^## ' $(MAKEFILE_LIST) | sed 's/^## //'
