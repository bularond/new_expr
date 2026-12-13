// Package ast exposes the same nodes to Expr visitors and to both compilers.
package ast

import original "github.com/expr-lang/expr/ast"

type (
	Node                   = original.Node
	Visitor                = original.Visitor
	NilNode                = original.NilNode
	IdentifierNode         = original.IdentifierNode
	IntegerNode            = original.IntegerNode
	FloatNode              = original.FloatNode
	BoolNode               = original.BoolNode
	StringNode             = original.StringNode
	ConstantNode           = original.ConstantNode
	UnaryNode              = original.UnaryNode
	BinaryNode             = original.BinaryNode
	ChainNode              = original.ChainNode
	MemberNode             = original.MemberNode
	SliceNode              = original.SliceNode
	CallNode               = original.CallNode
	BuiltinNode            = original.BuiltinNode
	ClosureNode            = original.ClosureNode
	PointerNode            = original.PointerNode
	ConditionalNode        = original.ConditionalNode
	VariableDeclaratorNode = original.VariableDeclaratorNode
	ArrayNode              = original.ArrayNode
	MapNode                = original.MapNode
	PairNode               = original.PairNode
)

func Walk(n *Node, v Visitor)         { original.Walk(n, v) }
func Patch(n *Node, replacement Node) { original.Patch(n, replacement) }
func Dump(n Node) string              { return original.Dump(n) }
