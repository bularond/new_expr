package vm

import (
	"bytes"

	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/checker"
)

// str in map(xs, .A + "/" + .B) only needs to compare the resulting
// strings. Avoid both []any and the intermediate strings for simple joins.
// The mapper is still eager, including errors after the first match.
func (c *compiler) stringMembership(n *ast.BinaryNode, m *ast.BuiltinNode) predicate {
	mapper, ok := m.Arguments[1].(*ast.ClosureNode)
	if !ok {
		return nil
	}
	var leftParts, rightParts []ast.Node
	if !c.stringParts(n.Left, &leftParts) || !c.stringParts(mapper.Node, &rightParts) {
		return nil
	}
	loc := m.Location()
	compile := func(nodes []ast.Node) []text {
		result := make([]text, len(nodes))
		for i, part := range nodes {
			result[i] = c.stringExpr(part, loc)
		}
		return result
	}
	left := compile(leftParts)
	source := c.node(m.Arguments[0])
	right := compile(rightParts)
	return func(f *frame) bool {
		var buf, candidate [64]byte
		key := appendParts(buf[:0], f, left)
		a := source(f)
		f.loc = loc
		size := a.Len()
		outer := f.iteration
		f.iteration = iteration{array: a}
		matched := false
		scratch := candidate[:0]
		for i := 0; i < size; i++ {
			f.index = i
			scratch = appendParts(scratch[:0], f, right)
			matched = matched || bytes.Equal(key, scratch)
		}
		f.iteration = outer
		f.loc = loc
		f.reserve(uint(size))
		return matched
	}
}

func appendParts(dst []byte, f *frame, parts []text) []byte {
	for _, part := range parts {
		dst = append(dst, part(f)...)
	}
	return dst
}

// Only plain typed strings. Dynamic values, optional chains and user-defined
// operations need Expr's regular evaluation and error reporting.
func (c *compiler) stringParts(n ast.Node, out *[]ast.Node) bool {
	if n.Type() != stringType {
		return false
	}
	switch v := n.(type) {
	case *ast.BinaryNode:
		return v.Operator == "+" && c.stringParts(v.Left, out) && c.stringParts(v.Right, out)
	case *ast.StringNode:
	case *ast.MemberNode:
		if ok, _, _ := checker.FieldIndex(c.cfg.Types, v); !ok || optionalBase(v) || mayCall(v) {
			return false
		}
	default:
		return false
	}
	*out = append(*out, n)
	return true
}
