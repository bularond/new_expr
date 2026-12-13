package vm

import (
	"reflect"

	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/file"
)

// condition returns a typed closure when a parent needs a bool. Calling a
// predicate directly avoids a trip through reflect.Value at every &&, ||
// and loop iteration. Dynamic results still use Expr's bool assertion.
func (c *compiler) condition(node ast.Node, at file.Location, operand bool) predicate {
	switch n := node.(type) {
	case *ast.ClosureNode:
		return c.condition(n.Node, at, false)
	case *ast.BoolNode:
		value := n.Value
		return func(*frame) bool { return value }
	case *ast.UnaryNode:
		if n.Operator == "!" || n.Operator == "not" {
			test := c.condition(n.Node, n.Location(), true)
			return func(f *frame) bool { return !test(f) }
		}
	case *ast.BinaryNode:
		switch n.Operator {
		case "and", "&&":
			a, b := c.condition(n.Left, n.Location(), true), c.condition(n.Right, at, true)
			return func(f *frame) bool { return a(f) && b(f) }
		case "or", "||":
			a, b := c.condition(n.Left, n.Location(), true), c.condition(n.Right, at, true)
			return func(f *frame) bool { return a(f) || b(f) }
		case "==", "!=", "<", ">", "<=", ">=":
			return c.compare(n)
		case "in":
			return c.in(n)
		case "matches":
			return c.matches(n)
		}
	}
	value := c.node(node)
	indirect := operand && (kind(node) == reflect.Pointer || kind(node) == reflect.Interface)
	return func(f *frame) bool {
		x := value(f)
		if indirect {
			x = deref(x)
		}
		f.loc = at
		return boolean(x)
	}
}

// Only fuse mappers that return actual booleans by construction. In a
// dynamic map, a type error belongs to the consuming predicate, after the
// map has evaluated all its elements (including side effects and errors).
func booleanResult(node ast.Node) bool {
	switch n := node.(type) {
	case *ast.ClosureNode:
		return booleanResult(n.Node)
	case *ast.BoolNode:
		return true
	case *ast.UnaryNode:
		return n.Operator == "!" || n.Operator == "not"
	case *ast.BinaryNode:
		switch n.Operator {
		case "and", "&&", "or", "||":
			return booleanResult(n.Right)
		case "==", "!=", "<", ">", "<=", ">=", "in", "matches", "contains", "startsWith", "endsWith":
			return true
		}
	case *ast.BuiltinNode:
		switch n.Name {
		case "any", "all", "none", "one":
			return true
		}
	}
	return false
}
