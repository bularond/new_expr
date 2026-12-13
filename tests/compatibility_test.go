package expr_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	expr "github.com/bularond/new_expr"
	"github.com/bularond/new_expr/ast"
	"github.com/bularond/new_expr/compiler"
	"github.com/bularond/new_expr/docgen"
	"github.com/bularond/new_expr/file"
	"github.com/bularond/new_expr/parser"
	"github.com/bularond/new_expr/vm"
	original "github.com/expr-lang/expr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type renameField struct{}

func (renameField) Visit(n *ast.Node) {
	if name, ok := (*n).(*ast.IdentifierNode); ok && name.Value == "legacy" {
		ast.Patch(n, &ast.IdentifierNode{Value: "First"})
	}
}

func TestPublicPackages(t *testing.T) {
	env := sample()
	compare(t, "legacy.Carrier == 'SU'", env, expr.Env(*env), expr.Patch(renameField{}))
	tree, err := parser.Parse("legacy.Carrier")
	require.NoError(t, err)
	ast.Walk(&tree.Node, renameField{})
	require.Contains(t, ast.Dump(tree.Node), "First")
	p, err := compiler.Compile(tree, nil)
	require.NoError(t, err)
	got, err := expr.Run(p, env)
	require.NoError(t, err)
	assert.Equal(t, "SU", got)
	assert.Equal(t, tree.Source, file.NewSource("legacy.Carrier"))
	assert.Contains(t, docgen.CreateDoc(env).Variables, docgen.Identifier("First"))
	var printed bytes.Buffer
	p.DisassembleWriter(&printed)
	assert.Equal(t, strings.Fields(p.Disassemble()), strings.Fields(printed.String()))
	assert.Empty(t, p.Bytecode)
}

func TestTypedMethodsAndMaps(t *testing.T) {
	env := sample()
	for _, src := range []string{
		"let method = Label; method('AB', 42)", "let method = First.Origin.String; method()",
		"let other = First.Terms; other?.Bags?.Weight", "Time.Format('2006-01-02') in ['1973-11-29','2000-01-01']",
		"repeat('x', 6)", "split('xy:vw', ':')", "[-First.Number, +First.Number]",
		"sortBy(Carriers,#)", "one(Carriers,# == 'SU')",
	} {
		t.Run(src, func(t *testing.T) {
			compare(t, src, env, expr.Env(contextEnv{}))
		})
	}
	type data struct{ Labels map[string]string }
	for _, x := range []*data{{}, {Labels: map[string]string{"group": "enabled"}}} {
		for _, src := range []string{"Labels['group'] == 'enabled'", "Labels['missing'] == ''", "Labels.group in ['enabled','disabled']"} {
			compare(t, src, x, expr.Env(data{}))
		}
	}
}

func TestJoinedMembership(t *testing.T) {
	type pair struct{ From, To string }
	type entry struct{ Route *pair }
	type env struct {
		Key    pair
		Routes []entry
	}
	key := pair{"AA", "BB"}
	const src = "Key.From + ':' + Key.To in map(Routes, .Route.From + ':' + .Route.To)"
	for _, tc := range []struct {
		name   string
		routes []entry
	}{
		{"empty", nil},
		{"match", []entry{{&key}}},
		{"miss", []entry{{&pair{"A", "B"}}}},
		{"late error", []entry{{&key}, {nil}}},
		{"long string", []entry{{&pair{strings.Repeat("A", 120), "B"}}, {&key}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := &env{key, tc.routes}
			for _, on := range []bool{true, false} {
				compare(t, src, input, expr.Env(env{}), expr.Optimize(on))
			}
		})
	}
	p, err := expr.Compile(src, expr.Env(env{}))
	require.NoError(t, err)
	old := vm.MemoryBudget
	t.Cleanup(func() { vm.MemoryBudget = old })
	vm.MemoryBudget = 2
	_, err = expr.Run(p, &env{key, []entry{{&key}, {&key}}})
	assert.ErrorContains(t, err, "memory budget exceeded")
}

func TestLateMapperError(t *testing.T) {
	errLate := errors.New("later error")
	fn := expr.Function("mixed", func(args ...any) (any, error) {
		if args[0] == 2 {
			return nil, errLate
		}
		return 123, nil
	})
	const code = "any(map([1,2], mixed(#)), #)"
	compare(t, code, nil, fn)
	p, err := expr.Compile(code, fn)
	require.NoError(t, err)
	_, err = expr.Run(p, nil)
	require.ErrorIs(t, err, errLate)
}

func TestValueMetadata(t *testing.T) {
	env := sample()
	for _, src := range []string{
		"sortBy(Carriers,#)", "one(Carriers,# == 'SU')", "First.Carrier == 'SU'",
		"any(['TK','SU','AA','AZ'], {First.Carrier == # and # in Carriers})",
		"Time.Format('2006-01-02') > '1970-01-01'", "map(Carriers,# + '!')",
		"First.Carrier + ':SU' in map(Segments[0].Flights, .Carrier + ':' + .Carrier)",
	} {
		t.Run(src, func(t *testing.T) {
			want, err := original.Compile(src, expr.Env(env))
			require.NoError(t, err)
			p, err := expr.Compile(src, expr.Env(env))
			require.NoError(t, err)
			assert.Equal(t, want.Constants, p.Constants)
			assert.Equal(t, want.Disassemble(), p.Disassemble())
			assert.Equal(t, want.Locations(), p.Locations())
		})
	}
}
