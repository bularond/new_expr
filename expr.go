// Package expr compiles Expr expressions into reusable Go closures.
//
// Use [Compile] with [Env] to check the input type, then call [Run] for
// each input. For a single calculation with dynamic names, use [Eval].
// The parser, checker, options and optimizer come from expr-lang v1.16.5.
package expr

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/bularond/new_expr/vm"
	upstream "github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/checker"
	"github.com/expr-lang/expr/conf"
	"github.com/expr-lang/expr/file"
	"github.com/expr-lang/expr/optimizer"
	"github.com/expr-lang/expr/parser"
)

// Option is shared so option builders can be used with both evaluators.
type Option = upstream.Option

// Env uses the fields, map entries and methods of env to check identifiers.
func Env(env any) Option { return upstream.Env(env) }

// AllowUndefinedVariables permits names missing from a previously specified Env.
func AllowUndefinedVariables() Option { return upstream.AllowUndefinedVariables() }

// Operator overloads a binary operator with the named functions.
func Operator(op string, fn ...string) Option { return upstream.Operator(op, fn...) }

// ConstExpr permits evaluating an environment function at compile time when
// all its arguments are constant. Register only deterministic, pure functions.
func ConstExpr(name string) Option { return upstream.ConstExpr(name) }

// AsAny accepts a dynamically typed result.
func AsAny() Option { return upstream.AsAny() }

// AsKind checks the result against the given reflection kind.
func AsKind(k reflect.Kind) Option { return upstream.AsKind(k) }

// AsBool requests a boolean result.
func AsBool() Option { return upstream.AsBool() }

// AsInt requests an int result, converting a numeric result when necessary.
func AsInt() Option { return upstream.AsInt() }

// AsInt64 requests an int64 result, converting a numeric result when necessary.
func AsInt64() Option { return upstream.AsInt64() }

// AsFloat64 requests a float64 result, converting a numeric result when necessary.
func AsFloat64() Option { return upstream.AsFloat64() }

// WarnOnAny rejects a dynamic result. Set the expected result kind first.
func WarnOnAny() Option { return upstream.WarnOnAny() }

// Optimize enables or disables Expr's AST optimizer. The default is true.
func Optimize(on bool) Option { return upstream.Optimize(on) }

// Patch registers an AST visitor to run before the final type check.
func Patch(v ast.Visitor) Option { return upstream.Patch(v) }

// Function registers fn and optional Go signatures for static argument checks.
func Function(name string, fn func(...any) (any, error), types ...any) Option {
	return upstream.Function(name, fn, types...)
}

// DisableAllBuiltins removes the default set of built-in functions.
func DisableAllBuiltins() Option { return upstream.DisableAllBuiltins() }

// DisableBuiltin disables a built-in function by name.
func DisableBuiltin(name string) Option { return upstream.DisableBuiltin(name) }

// EnableBuiltin restores a previously disabled built-in function.
func EnableBuiltin(name string) Option { return upstream.EnableBuiltin(name) }

// WithContext supplies the named context to compatible function calls.
func WithContext(name string) Option { return upstream.WithContext(name) }

// Compile checks and optimizes the expression once. The resulting program is
// safe for concurrent Run calls with independent environments.
func Compile(input string, ops ...Option) (*vm.Program, error) {
	// Keep the front-end pass order of expr-lang/expr v1.16.5 (MIT, see LICENSE).
	cfg := conf.CreateNew()
	for _, op := range ops {
		op(cfg)
	}
	for name := range cfg.Disabled {
		delete(cfg.Builtins, name)
	}
	cfg.Check()
	tree, err := parser.ParseWithConfig(input, cfg)
	if err != nil {
		return nil, err
	}
	for i := 0; i < 1000 && len(cfg.Visitors) > 0; i++ {
		more := false
		for _, v := range cfg.Visitors {
			// Visitors can repair type errors and depend on types from the previous pass.
			_, _ = checker.Check(tree, cfg)
			ast.Walk(&tree.Node, v)
			if repeat, ok := v.(interface{ ShouldRepeat() bool }); ok {
				more = more || repeat.ShouldRepeat()
			}
		}
		if !more {
			break
		}
	}
	if _, err := checker.Check(tree, cfg); err != nil {
		return nil, err
	}
	if cfg.Optimize {
		if err := optimizer.Optimize(&tree.Node, cfg); err != nil {
			var e *file.Error
			if errors.As(err, &e) {
				return nil, e.Bind(tree.Source)
			}
			return nil, err
		}
	}
	return vm.Compile(tree, cfg)
}

// Run evaluates a previously compiled expression.
func Run(program *vm.Program, env any) (any, error) { return vm.Run(program, env) }

// Eval compiles with dynamic name resolution and evaluates the expression.
func Eval(input string, env any) (any, error) {
	if _, ok := env.(Option); ok {
		return nil, fmt.Errorf("misused expr.Eval: second argument (env) should be passed without expr.Env")
	}
	p, err := Compile(input)
	if err != nil {
		return nil, err
	}
	return Run(p, env)
}
