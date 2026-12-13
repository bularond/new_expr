package expr_test

import (
	"testing"

	expr "github.com/bularond/new_expr"
	"github.com/bularond/new_expr/ast"
	"github.com/bularond/new_expr/compiler"
	"github.com/bularond/new_expr/parser"
	"github.com/bularond/new_expr/vm"
	legacy "github.com/expr-lang/expr/compiler"
	"github.com/expr-lang/expr/conf"
	legacyvm "github.com/expr-lang/expr/vm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Clients that supply a tree to compiler.Compile can skip the type checker
// and can rewrite nodes after parsing. Exercise that API with the same trees
// in both compilers.
func TestCompileParsedTree(t *testing.T) {
	for _, tc := range []struct {
		name, src   string
		input, want any
		rewrite     func(ast.Node)
	}{
		{
			name: "restore outer variable",
			src:  "let n = 1; [(let n = 2; n), n]",
			want: []any{2, 1},
		},
		{
			name:  "resolve method from type table",
			src:   "Label('SU', 42)",
			input: contextEnv{},
			want:  "SU42",
		},
		{
			name: "map with unwrapped body",
			src:  "'SU' in map(['TK', 'SU'], #)",
			want: true,
			rewrite: func(node ast.Node) {
				mapper := node.(*ast.BinaryNode).Right.(*ast.BuiltinNode)
				mapper.Arguments[1] = mapper.Arguments[1].(*ast.ClosureNode).Node
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := conf.CreateNew()
			cfg.Types = conf.CreateTypesTable(tc.input)
			tree, err := parser.ParseWithConfig(tc.src, cfg)
			require.NoError(t, err)
			if tc.rewrite != nil {
				tc.rewrite(tree.Node)
			}
			ref, err := legacy.Compile(tree, cfg)
			require.NoError(t, err)
			want, err := legacyvm.Run(ref, tc.input)
			require.NoError(t, err)
			require.Equal(t, tc.want, want)
			p, err := compiler.Compile(tree, cfg)
			require.NoError(t, err)

			got, err := vm.Run(p, tc.input)

			assert.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}
}

// A custom visitor may leave a node the compiler does not recognize.
type unsupportedNode struct{ ast.IntegerNode }

func TestInvalidSyntaxTree(t *testing.T) {
	for _, tc := range []struct {
		name string
		node ast.Node
	}{
		{"unknown node", &unsupportedNode{}},
		{"unknown builtin", &ast.BuiltinNode{Name: "missing"}},
		{"unknown loop variable", &ast.PointerNode{Name: "previous"}},
		{"unary operator", &ast.UnaryNode{Operator: "~", Node: &ast.IntegerNode{Value: 1}}},
		{"binary operator", &ast.BinaryNode{Operator: "<<", Left: &ast.IntegerNode{Value: 1}, Right: &ast.IntegerNode{Value: 2}}},
		{"bad regexp literal", &ast.BinaryNode{Operator: "matches", Left: &ast.StringNode{Value: "SU"}, Right: &ast.StringNode{Value: "["}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := &parser.Tree{Node: tc.node}
			cfg := conf.CreateNew()
			_, want := legacy.Compile(tree, cfg)
			require.Error(t, want)

			p, err := compiler.Compile(tree, cfg)

			assert.Nil(t, p)
			assert.EqualError(t, err, want.Error())
		})
	}
}

func TestEmptyProgram(t *testing.T) {
	result, err := expr.Run(&vm.Program{}, nil)

	assert.Nil(t, result)
	assert.NoError(t, err)
}

func TestLegacyProgramDiagnostics(t *testing.T) {
	raw := vm.Program{Bytecode: []vm.Opcode{vm.OpPush}, Arguments: []int{0}, Constants: []any{"test"}}
	ref := legacyvm.Program{Bytecode: raw.Bytecode, Arguments: raw.Arguments, Constants: raw.Constants}
	assert.Equal(t, ref.Disassemble(), raw.Disassemble())
	assert.Equal(t, ref.Locations(), raw.Locations())

	result, err := expr.Run(&raw, nil)

	assert.Nil(t, result)
	assert.EqualError(t, err, "invalid opcode")
}
