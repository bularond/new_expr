# Contributing

Use Go 1.23 or newer. The checks below use Make, Python 3 for the upstream
suite and a C compiler for Go's race detector.

## Local checks

| Command | What it runs |
| --- | --- |
| `make check` | Formatting check, module verification, vet, unit tests and race detection |
| `make coverage` | Tests with cross-package coverage and a combined `coverage.out` |
| `make upstream` | Expr's expression, VM and language tests plus the differential corpus |
| `make fuzz` | 30 seconds of input fuzzing against the reference VM |
| `make bench` | Five samples of the rule and environment benchmarks |

Run `go test ./...` for the full Go suite. The [tests](tests/) directory
contains public API tests, differential tests, benchmarks and the fuzz target.
Package examples live beside the code they document. Tests of unexported VM
helpers stay in [vm](vm/).

To inspect uncovered statements, run `go tool cover -html=coverage.out`.
Use the combined profile because the API tests exercise several packages.
Allocation checks run in regular builds because the race detector can discard
entries from `sync.Pool`.

## Changing the evaluator

1. Add a small regression case. Compare the result's Go type, its value and
   the error against the original Expr VM. Include nil or empty inputs when
   the evaluation path depends on them.
2. For a specialized predicate, test both outcomes and short-circuit behavior.
   Include a case that exercises the general path.
3. Run `make check` and `make upstream`. For performance changes, include the
   Go version, architecture, command and results for both evaluators.

[validation/upstream.py](validation/upstream.py) copies the tests from the
Expr version selected by `go.mod` into a temporary module. It redirects the
relevant imports, adds a [differential test](validation/testdata/parity_test.go)
and leaves the module cache and checkout untouched. The comparison runs with
optimization enabled and disabled. A legacy upstream example requires
`-vet=off` in the temporary module. The library itself runs through `go vet`.

A minimized reproducer with synthetic data is ideal for bug reports.
Include the expression, environment type, expected result and actual result.
