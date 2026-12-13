# Evaluator benchmarks

`make bench` runs the benchmarks in [tests/allocation_test.go](tests/allocation_test.go).
Each sub-benchmark compiles its program before the timer starts, evaluates a
fixed synthetic input repeatedly and checks the result. The command uses
`-cpu=1 -benchtime=200ms -count=5 -benchmem`.

## Rules

The table shows medians from five runs on an Apple M4 Pro (darwin/arm64,
Go 1.27.1). Both evaluators receive the same pointer and use the same Expr
v1.16.5 front end, default optimization settings and boolean result type.

| Predicate | Expr VM ns/op | Closures ns/op | Expr VM allocs/op | Closures allocs/op |
| --- | ---: | ---: | ---: | ---: |
| Format and compare a date | 346.4 | 80.3 | 7 | 0 |
| String suffix | 57.3 | 32.5 | 3 | 0 |
| String concatenation inside `map` | 643.1 | 109.9 | 23 | 0 |
| Field equality | 47.0 | 26.4 | 2 | 0 |
| Nested `none` and `any` | 449.4 | 93.5 | 12 | 0 |
| Nested predicates with `map` | 837.5 | 133.7 | 23 | 0 |
| String method and membership | 1171.0 | 159.6 | 22 | 0 |
| Slice membership | 108.3 | 34.5 | 5 | 0 |
| Optional chaining | 71.5 | 48.6 | 2 | 0 |
| Regular expression | 937.1 | 57.8 | 30 | 0 |

The allocation tests use `testing.AllocsPerRun` after warm-up. A fresh call
can allocate scratch space. Different methods, data distributions and result
types can also change allocation behavior.

## Passing a large environment

`BenchmarkLargeEnv` runs one compiled predicate, `First.Number == 32`, with
three ways of passing the same struct. All three expose a value to `$env`.

| Input | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `expr.Run(p, env)` each time | 102.7 | 448 | 1 |
| `expr.Run(p, boxed)` after `var boxed any = env` | 25.8 | 0 | 0 |
| `machine.RunRef(p, &env)` | 26.9 | 0 | 0 |

Boxing once works well for a fixed snapshot. `RunRef` reads the current
value on each call and avoids copying the entire struct into an interface.
Keep the input stable during evaluation. Accessing `$env` as a returned
value or as a function argument can still require a copy.

## Reproduce

```sh
go version
make bench
go test -count=1 -run '^(TestNoAllocationsAfterWarmup|TestRunRefNoBoxing)$' ./tests
```

`-cpu=1` sets `GOMAXPROCS` to one. It does not impose a CPU quota.
These timings exclude compilation and measure steady-state evaluation.
For an application-level comparison, include input construction, callbacks,
representative result sizes, concurrency and your deployment's CPU limits.
