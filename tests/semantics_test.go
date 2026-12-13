package expr_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	expr "github.com/bularond/new_expr"
	"github.com/bularond/new_expr/vm"
	original "github.com/expr-lang/expr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type changing struct {
	Number   int
	Flag     bool
	Word     string
	Items    []int
	Fixed    [3]int
	Dynamic  []any
	Child    *flight
	Selected map[string]int
	Calls    int
}

func (e *changing) Update() int {
	e.Calls++
	e.Number = 9
	return 3
}
func (e *changing) Flip() bool {
	e.Flag = !e.Flag
	return true
}
func (e *changing) Words() []string {
	e.Word = "changed"
	return []string{"first"}
}
func (e *changing) Pattern() string {
	e.Word = "changed"
	return "^first$"
}
func (e *changing) Key() string {
	e.Selected = map[string]int{"a": 99}
	return "a"
}
func (e *changing) Reset() bool {
	e.Items = nil
	e.Fixed = [3]int{}
	e.Calls++
	return true
}
func (e *changing) Replace() bool {
	e.Dynamic[0] = 7
	return true
}
func (e *changing) First(a, b int) int { return a }

func TestEvaluationOrder(t *testing.T) {
	makeEnv := func() *changing {
		return &changing{
			Number: 3, Flag: true, Word: "first",
			Items: []int{1, 2, 3}, Fixed: [3]int{1, 2, 3},
			Dynamic: []any{1, 2, 3}, Selected: map[string]int{"a": 1},
		}
	}
	for _, src := range []string{
		"Number == Update()",
		"Number < Update() + 1",
		"Flag == Flip()",
		"Word in Words()",
		"Number in map(filter(Items, # > 0), Update())",
		"Word matches Pattern()",
		"Selected[Key()]",
		"let before = Number; before == Update()",
		"First(Number, Update())",
		"reduce(Items, Update() + #acc, Number)",
		"reduce(Items, #index == 0 ? Number : Update() + #acc, 0)",
		"Child?.Carrier[0:1] ?? 'absent'",
		"all(Items, Reset() and # > 0)",
		"all(Fixed, Reset() and # > 0)",
		"find(Items, # > 5) == 0",
		"map(Dynamic, Replace() ? # : 0)",
		"Child?.Origin.String() ?? 'absent'",
		"Child?.Origin.String()",
		"Child?.Origin.String == nil",
		"Child?.Carrier == Key()",
		"Child?.Carrier != Key()",
		"Child?.Carrier < Key()",
		"Flag || Update() > 0",
	} {
		t.Run(src, func(t *testing.T) {
			for _, optimize := range []bool{false, true} {
				env, refEnv := makeEnv(), makeEnv()
				opts := []expr.Option{expr.Env(env), expr.Optimize(optimize)}
				ref, err := original.Compile(src, opts...)
				require.NoError(t, err)
				want, refErr := original.Run(ref, refEnv)
				p, err := expr.Compile(src, opts...)
				require.NoError(t, err)
				got, err := expr.Run(p, env)
				assert.Equal(t, fmt.Sprint(refErr), fmt.Sprint(err))
				assert.Equal(t, want, got)
				assert.Equal(t, refEnv, env)
			}
		})
	}
}

func TestDynamic(t *testing.T) {
	env := map[string]any{
		"point":  map[string]any{"n": 42},
		"words":  []any{nil, "hello"},
		"nilptr": (*int)(nil),
		"fn":     func(s string) string { return strings.ToUpper(s) },
	}
	for _, src := range []string{
		"point[words[0]]", "len(point.n)", "not point.n",
		"point.n + 1", "words[1]", "words[-1]", "fn('ok')", "missing ?? 42",
		"nilptr == nil", "$env['point'].n", "words[3]", "point + 1",
		"false && words[4]", "words[0]?.k ?? 7", "words[0] == nil", "map(words, # ?? 'missing')",
	} {
		t.Run(src, func(t *testing.T) {
			want, refErr := original.Eval(src, env)
			got, err := expr.Eval(src, env)
			assert.Equal(t, fmt.Sprint(refErr), fmt.Sprint(err))
			assert.Equal(t, want, got)
			opts := []expr.Option{expr.Env(env), expr.AllowUndefinedVariables()}
			_, compileErr := original.Compile(src, opts...)
			if compileErr != nil {
				_, err := expr.Compile(src, opts...)
				require.EqualError(t, err, compileErr.Error())
			} else {
				compare(t, src, env, opts...)
			}
		})
	}
	_, err := expr.Eval("1", expr.Env(env))
	require.Error(t, err)
}

func TestContextAndOptions(t *testing.T) {
	type key struct{}
	env := map[string]any{
		"ctx":    context.WithValue(context.Background(), key{}, "test"),
		"lookup": func(ctx context.Context, s string) string { return ctx.Value(key{}).(string) + s },
		"upper":  strings.ToUpper,
	}
	compare(t, "lookup('!')", env, expr.Env(env), expr.WithContext("ctx"))
	compare(t, "upper('abc')", env, expr.Env(env), expr.ConstExpr("upper"))
	compare(t, "len('ok')", env, expr.DisableAllBuiltins(), expr.EnableBuiltin("len"))
	_, err := expr.Compile("a", expr.Env(map[string]any{"a": nil}), expr.AsBool(), expr.WarnOnAny())
	require.Error(t, err)
	_, err = expr.Run(nil, nil)
	require.EqualError(t, err, "program is nil")
}

func TestReentrantRun(t *testing.T) {
	var p *vm.Program
	var err error
	recurse := expr.Function("apply", func(args ...any) (any, error) {
		return expr.Run(p, map[string]any{"x": args[0]})
	}, new(func(int) int))
	p, err = expr.Compile("let prev = x; x > 0 ? apply(x - 1) + prev : 0", expr.Env(map[string]any{"x": 0}), recurse)
	require.NoError(t, err)
	for _, n := range []int{10, 1, 6, 0, 15} {
		got, err := expr.Run(p, map[string]any{"x": n})
		require.NoError(t, err)
		assert.Equal(t, n*(n+1)/2, got)
	}
}

func TestEagerMapBudget(t *testing.T) {
	prev := vm.MemoryBudget
	t.Cleanup(func() { vm.MemoryBudget = prev })
	env := map[string]any{"xs": []int{1, 2, 3}}
	for _, src := range []string{"any(map(xs,# > 0),#)", "all(map(xs,# < 0),#)", "none(map(xs,# == 1),#)", "count(map(xs,# >= 1))"} {
		t.Run(src, func(t *testing.T) {
			p, err := expr.Compile(src, expr.Env(env))
			require.NoError(t, err)
			vm.MemoryBudget = 3
			_, err = expr.Run(p, env)
			require.ErrorContains(t, err, "memory budget exceeded")
			vm.MemoryBudget = 4
			_, err = expr.Run(p, env)
			require.NoError(t, err)
		})
	}
}

func TestDateAndStrings(t *testing.T) {
	env := sample()
	for _, src := range []string{
		"Time.Format('2006-01-02') == '1973-11-29'",
		"Time.Format('15:04') > '01:23'",
		"Time.Format(First.Carrier) == 'SU'",
		"Time.Year() == 1973",
		"First.Carrier < Transfer.String()",
		"First.Carrier == First.Carrier",
		"Time.Format('2006-01-02') != '2000-01-01'",
		"Time.Format('Monday, January 2, 2006 15:04:05 -0700 MST')",
		"hasSuffix(First.Carrier,'U')", "hasPrefix(First.Carrier,'S')",
	} {
		t.Run(src, func(t *testing.T) {
			for _, e := range []any{env, *env} {
				compare(t, src, e, expr.Env(contextEnv{}))
			}
		})
	}
}

// A panic while iterating must not leave an active header, a let binding or
// an unfinished nested array in a later evaluation. Previous results belong
// to their caller even when a subsequent run uses the same pooled frame.
func TestRunRecoveryAndResultOwnership(t *testing.T) {
	const src = "let n = First.Number; map(Segments, map(.Flights, .Origin.String() == 'LED' && .Terms.Bags.Weight > 0 ? n : 0))"
	p, err := expr.Compile(src, expr.Env(contextEnv{}))
	require.NoError(t, err)
	valid, invalid := sample(), sample()
	invalid.Segments[0].Flights[0].Terms = nil
	result, err := expr.Run(p, valid)
	require.NoError(t, err)
	for i := 0; i < 100; i++ {
		got, err := expr.Run(p, invalid)
		require.Error(t, err)
		require.Nil(t, got)
		valid.First.Number = i
		got, err = expr.Run(p, valid)
		require.NoError(t, err)
		require.Equal(t, []any{[]any{i, 0}, []any{0}}, got)
	}
	require.Equal(t, []any{[]any{32, 0}, []any{0}}, result)
}

func TestRegisteredFunctionKeepsArguments(t *testing.T) {
	keep := expr.Function("keep", func(values ...any) (any, error) {
		return values, nil
	})
	env := sample()
	p, err := expr.Compile("keep(First.Number, First.Carrier)", expr.Env(env), keep)
	require.NoError(t, err)
	first, err := expr.Run(p, env)
	require.NoError(t, err)
	env.First.Number = 2
	env.First.Carrier = "TK"
	next, err := expr.Run(p, env)
	require.NoError(t, err)
	assert.Equal(t, []any{32, "SU"}, first)
	assert.Equal(t, []any{2, "TK"}, next)
}
