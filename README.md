# new_expr

Compile [Expr](https://github.com/expr-lang/expr/tree/v1.16.5) rules into reusable Go closures.
The package keeps the familiar `expr.Compile` and `expr.Run` API for applications that
evaluate the same rules against many inputs.

Expr v1.16.5 handles parsing, type checking and AST optimization. This library compiles
the resulting tree to Go functions. Each run calls the root function with its own
scratch space. There is no bytecode dispatch in the evaluation path.

[CI](https://github.com/bularond/new_expr/actions/workflows/ci.yml) ·
[Benchmarks](PERFORMANCE.md) · [Contributing](CONTRIBUTING.md) · [MIT license](LICENSE)

## Install

Use Go 1.23 or later. For a private checkout, make sure Git can authenticate
to GitHub and include this module in `GOPRIVATE`.

```sh
GOPRIVATE=github.com/bularond/new_expr go get github.com/bularond/new_expr@v0.1.0
```

## Compile once, run many times

```go
package main

import (
	"fmt"
	"log"

	expr "github.com/bularond/new_expr"
)

type Offer struct {
	Price int
	Tags  []string
}

func main() {
	program, err := expr.Compile(
		"Price < 200 && 'direct' in Tags",
		expr.Env(Offer{}),
		expr.AsBool(),
	)
	if err != nil {
		log.Fatal(err)
	}

	offers := []Offer{
		{Price: 150, Tags: []string{"direct"}},
		{Price: 220, Tags: []string{"direct"}},
	}
	for i := range offers {
		match, err := expr.Run(program, &offers[i])
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(match)
	}
}
```

This prints `true` and then `false`. Use `expr.Eval` for one-off expressions.
It compiles the expression on every call.

### Large inputs

Passing a large struct by value to `expr.Run` can allocate a copy on each call.
If the expression expects a value in `$env`, use `vm.VM.RunRef` to borrow it
through a non-nil pointer. Keep the value unchanged until the call returns.

```go
// Import "github.com/bularond/new_expr/vm".
var machine vm.VM
match, err := machine.RunRef(program, &offers[i])
```

See the [runnable RunRef example](vm/example_test.go). If your expression
expects `$env` itself to be a pointer, use `expr.Run(program, &offers[i])`.

### Concurrency and allocations

- Share a compiled program between goroutines. Treat its fields, constants and
  AST as read-only. The caller is responsible for safe access to inputs and
  registered functions.
- Set `vm.MemoryBudget` before starting concurrent evaluations. It limits
  collection sizes within a run.
- The [allocation tests](tests/allocations_norace_test.go) cover ten warmed-up
  predicates and repeated `RunRef` calls. Cold scratch pools, dynamic calls,
  user functions and expressions that build results can still allocate.
  [Measure your own workload](PERFORMANCE.md) before switching.

## Migrating from Expr v1.16.5

Change import paths in the code that compiles, stores and evaluates a program.
The root package name stays `expr`.

```diff
- "github.com/expr-lang/expr"
- "github.com/expr-lang/expr/vm"
+ "github.com/bularond/new_expr"
+ "github.com/bularond/new_expr/vm"
```

The two libraries share `expr.Option`. Each has its own `*vm.Program` type.
Keep the original Expr module in the dependency graph. A module-wide `replace`
would redirect this compiler's own imports of the Expr front end.

The compatibility target is the root API and the parts of `vm`, `vm/runtime`,
`ast`, `file`, `parser`, `compiler` and `docgen` exposed here. Test your code
against the exact Expr version selected by `go list -m github.com/expr-lang/expr`.

- `Source` and `Node` expose the source and optimized tree. `Disassemble`,
  `DisassembleWriter` and `Locations` build a bytecode listing on demand.
- Compiled closures leave `Bytecode` and `Arguments` empty. Executing hand-built
  bytecode and stepping through a VM stack are unsupported.

## Development

Run `make check` for formatting, module checks, vet, tests and the race detector.
Use `make upstream` to run the upstream expression and VM suites and compare
results and errors with both optimizer settings. See the [validation guide](CONTRIBUTING.md)
for coverage and fuzzing.

## License

[MIT](LICENSE). This project uses and adapts code from
[Expr by Anton Medvedev and contributors](https://github.com/expr-lang/expr/tree/v1.16.5).
