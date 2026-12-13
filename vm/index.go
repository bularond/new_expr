package vm

import (
	"reflect"

	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/checker"
)

// For any(['a','b',...], {Code == # && ...}) only the element equal to
// Code can reach the rest of the predicate. Keep the original element and
// index for that one evaluation. Decline the optimization when calls can
// mutate Code or a duplicate could make the suffix run more than once.
func (c *compiler) indexed(input, test ast.Node, check predicate, none bool) eval {
	list, ok := input.(*ast.ConstantNode)
	if !ok {
		return nil
	}
	items, ok := list.Value.([]any)
	if !ok || len(items) < 4 || mayCall(test) {
		return nil
	}
	if body, ok := test.(*ast.ClosureNode); ok {
		test = body.Node
	}
	first, ok := test.(*ast.BinaryNode)
	for ok && (first.Operator == "and" || first.Operator == "&&") {
		first, ok = first.Left.(*ast.BinaryNode)
	}
	if !ok || first.Operator != "==" {
		return nil
	}
	key, other := first.Left, first.Right
	if identity(key) {
		key, other = other, key
	}
	if !identity(other) || key.Type() != stringType || !c.envField(key) {
		return nil
	}
	byValue := make(map[string]int, len(items))
	for i, item := range items {
		s, ok := item.(string)
		if !ok {
			return nil
		}
		if _, exists := byValue[s]; exists {
			return nil
		}
		byValue[s] = i
	}
	field, array := c.node(key), reflect.ValueOf(items)
	return func(f *frame) reflect.Value {
		index, found := byValue[asString(field(f))]
		if !found {
			return reflect.ValueOf(none)
		}
		outer := f.iteration
		f.iteration = iteration{array: array, index: index}
		match := check(f)
		f.iteration = outer
		return reflect.ValueOf(match != none)
	}
}

func (c *compiler) envField(n ast.Node) bool {
	field, _, _ := checker.FieldIndex(c.cfg.Types, n)
	switch v := n.(type) {
	case *ast.IdentifierNode:
		return field
	case *ast.MemberNode:
		return field && !v.Optional && c.envField(v.Node)
	default:
		return false
	}
}
