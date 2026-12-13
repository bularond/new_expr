package vm

import (
	"bytes"
	"cmp"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/checker"
	"github.com/expr-lang/expr/file"
	rt "github.com/expr-lang/expr/vm/runtime"
)

func (c *compiler) binary(n *ast.BinaryNode) eval {
	op, loc := n.Operator, n.Location()
	switch op {
	case "&&", "and", "||", "or":
		l, r := c.condition(n.Left, loc, true), c.operand(n.Right)
		short := op == "or" || op == "||"
		return func(f *frame) reflect.Value {
			if l(f) == short {
				return reflect.ValueOf(short)
			}
			return r(f)
		}
	case "??":
		l, r := c.operand(n.Left), c.operand(n.Right)
		return func(f *frame) reflect.Value {
			if v := l(f); !isNil(v) {
				return v
			}
			return r(f)
		}
	case "==", "!=", "<", ">", "<=", ">=":
		return asValue(c.compare(n))
	case "in":
		return asValue(c.in(n))
	case "matches":
		return asValue(c.matches(n))
	case "contains", "startsWith", "endsWith":
		l, r := beforeCall(c.operand(n.Left), n.Right), c.operand(n.Right)
		check := strings.Contains
		if op == "startsWith" {
			check = strings.HasPrefix
		}
		if op == "endsWith" {
			check = strings.HasSuffix
		}
		return asValue(func(f *frame) bool {
			x, y := l(f), r(f)
			f.loc = loc
			return check(asString(x), asString(y))
		})
	}
	l, r := c.operand(n.Left), c.operand(n.Right)
	switch op {
	case "+":
		return arithmetic(l, r, loc, rt.Add)
	case "-":
		return arithmetic(l, r, loc, rt.Subtract)
	case "*":
		return arithmetic(l, r, loc, rt.Multiply)
	case "/":
		return arithmetic(l, r, loc, rt.Divide)
	case "%":
		return arithmetic(l, r, loc, rt.Modulo)
	case "**", "^":
		return arithmetic(l, r, loc, rt.Exponent)
	case "..":
		return func(f *frame) reflect.Value {
			x, y := box(l(f)), box(r(f))
			f.loc = loc
			lo, hi := rt.ToInt(x), rt.ToInt(y)
			f.reserve(uint(max(hi-lo+1, 0)))
			return reflect.ValueOf(rt.MakeRange(lo, hi))
		}
	}
	panic(fmt.Sprintf("unknown operator (%v)", op))
}

func arithmetic[T any](left, right eval, loc file.Location, op func(any, any) T) eval {
	return func(f *frame) reflect.Value {
		x, y := box(left(f)), box(right(f))
		f.loc = loc
		return reflect.ValueOf(op(x, y))
	}
}

// Select the comparison once. In particular, integers are never compared via
// a float64 conversion unless at least one operand is a float (Expr rules).
func comparison[T cmp.Ordered](op string) func(T, T) bool {
	switch op {
	case "==":
		return func(a, b T) bool { return a == b }
	case "!=":
		return func(a, b T) bool { return a != b }
	case "<":
		return func(a, b T) bool { return a < b }
	case ">":
		return func(a, b T) bool { return a > b }
	case "<=":
		return func(a, b T) bool { return a <= b }
	case ">=":
		return func(a, b T) bool { return a >= b }
	}
	panic("unknown comparison")
}

func (c *compiler) compare(n *ast.BinaryNode) predicate {
	op, loc := n.Operator, n.Location()
	eq, neg := op == "==" || op == "!=", op == "!="
	lt, rtp := n.Left.Type(), n.Right.Type()
	if c.definiteString(n.Left) && c.definiteString(n.Right) {
		if fast := c.timeCompare(n); fast != nil {
			return fast
		}
		a := c.stringExpr(n.Left, loc)
		if literal, ok := n.Right.(*ast.StringNode); ok && eq {
			target := literal.Value
			c.record(target)
			return func(f *frame) bool { return (a(f) == target) != neg }
		}
		b := c.stringExpr(n.Right, loc)
		compare := comparison[string](op)
		return func(f *frame) bool { return compare(a(f), b(f)) }
	}
	left, right := beforeCall(c.operand(n.Left), n.Right), c.operand(n.Right)
	if eq {
		if _, ok := n.Right.(*ast.NilNode); ok {
			return func(f *frame) bool { return isNil(left(f)) != neg }
		}
		if _, ok := n.Left.(*ast.NilNode); ok {
			return func(f *frame) bool { return isNil(right(f)) != neg }
		}
		if lt == stringType && rtp == stringType {
			// A chain or lookup can yield nil despite the checker's string
			// type. Evaluate both operands before OpEqualString's assertions.
			return func(f *frame) bool {
				a, b := left(f), right(f)
				f.loc = loc
				return (asString(a) == asString(b)) != neg
			}
		}
		if lt == intType && rtp == intType {
			return func(f *frame) bool {
				a, b := left(f), right(f)
				f.loc = loc
				if a.Kind() == reflect.Int && b.Kind() == reflect.Int && a.Type() == intType && b.Type() == intType {
					return (a.Int() == b.Int()) != neg
				}
				return (box(a).(int) == box(b).(int)) != neg
			}
		}
	}
	// Type information on a patched expression may be missing. Check both
	// values before taking a fast path. Named numbers have their own semantics
	// (notably time.Duration) and use the shared runtime.
	intCompare, floatCompare := comparison[int](op), comparison[float64](op)
	generic := map[string]func(any, any) bool{
		"==": rt.Equal, "!=": rt.Equal, "<": rt.Less, "<=": rt.LessOrEqual, ">": rt.More, ">=": rt.MoreOrEqual,
	}[op]
	return func(f *frame) bool {
		a, b := left(f), right(f)
		f.loc = loc
		if a.IsValid() && b.IsValid() {
			if eq && a.Type() == b.Type() {
				switch a.Kind() {
				case reflect.String:
					return (a.String() == b.String()) != neg
				case reflect.Bool:
					return (a.Bool() == b.Bool()) != neg
				}
			}
			if primitiveNumber(a) && primitiveNumber(b) {
				if a.CanFloat() || b.CanFloat() {
					return floatCompare(floatValue(a), floatValue(b))
				}
				// Preserve the original operand types when widening an unsigned
				// left operand. On amd64 with -race the Expr helpers can give
				// different results if both operands are converted to int first.
				if a.CanInt() || a.Type().Size() >= b.Type().Size() {
					return intCompare(integerValue(a), integerValue(b))
				}
			}
		}
		return generic(box(a), box(b)) != neg
	}
}

// Formatting a time just to test a bound need not allocate the resulting
// string. Restrict this to the standard library receiver with literal layout
// and bound. Other methods named Format must still execute as written.
func (c *compiler) timeCompare(n *ast.BinaryNode) predicate {
	call, ok := n.Left.(*ast.CallNode)
	if !ok || len(call.Arguments) != 1 {
		return nil
	}
	m, ok := call.Callee.(*ast.MemberNode)
	if !ok || optionalBase(m.Node) || m.Node.Type() != reflect.TypeFor[time.Time]() {
		return nil
	}
	ok, index, name := checker.MethodIndex(c.cfg.Types, m)
	layout, constantLayout := call.Arguments[0].(*ast.StringNode)
	target, constantTarget := n.Right.(*ast.StringNode)
	if !ok || name != "Format" || !constantLayout || !constantTarget {
		return nil
	}
	format, bound := layout.Value, []byte(target.Value)
	c.record(format)
	receiver := c.node(m.Node)
	c.record(&rt.Method{Name: name, Index: index})
	c.record(target.Value)
	compare, loc := comparison[int](n.Operator), call.Location()
	return func(f *frame) bool {
		v := receiver(f)
		f.loc = loc
		var t time.Time
		if v.CanAddr() {
			t = *v.Addr().Interface().(*time.Time)
		} else {
			t = box(v).(time.Time)
		}
		var scratch [64]byte
		formatted := t.AppendFormat(scratch[:0], format)
		return compare(bytes.Compare(formatted, bound), 0)
	}
}

func primitiveNumber(v reflect.Value) bool {
	k := v.Kind()
	return (k >= reflect.Int && k <= reflect.Float64 && k != reflect.Uintptr) && v.Type().PkgPath() == ""
}
func integerValue(v reflect.Value) int {
	if v.CanInt() {
		return int(v.Int())
	}
	return int(v.Uint())
}
func floatValue(v reflect.Value) float64 {
	if v.CanFloat() {
		return v.Float()
	}
	if v.CanInt() {
		return float64(v.Int())
	}
	return float64(v.Uint())
}

func asString(v reflect.Value) string {
	if v.Kind() == reflect.String && v.Type() == stringType {
		return v.String()
	}
	return box(v).(string)
}

func (c *compiler) in(n *ast.BinaryNode) predicate {
	if m, ok := n.Right.(*ast.BuiltinNode); ok && m.Name == "map" {
		if contains := c.stringMembership(n, m); contains != nil {
			return contains
		}
	}
	loc := n.Location()
	// The optimizer turns literal lists into sets. Avoid reflect.MapIndex
	// and allocating a copy of the string key for this common case.
	if constant, ok := n.Right.(*ast.ConstantNode); ok {
		if set, ok := constant.Value.(map[string]struct{}); ok && c.definiteString(n.Left) {
			left := c.stringExpr(n.Left, loc)
			c.record(set)
			return func(f *frame) bool {
				_, found := set[left(f)]
				return found
			}
		}
	}
	left, right := beforeCall(c.operand(n.Left), n.Right), c.operand(n.Right)
	return func(f *frame) bool {
		key, collection := left(f), right(f)
		f.loc = loc
		if collection.Kind() == reflect.Slice && collection.Type().Elem() == stringType && key.Kind() == reflect.String && key.Type() == stringType {
			s := key.String()
			for i := 0; i < collection.Len(); i++ {
				if collection.Index(i).String() == s {
					return true
				}
			}
			return false
		}
		if collection.Kind() == reflect.Map {
			if !key.IsValid() {
				key = reflect.Zero(collection.Type().Key())
			}
			return collection.MapIndex(key).IsValid()
		}
		return rt.In(box(key), box(collection))
	}
}

// A literal to the left of ?? is never nil. Expr parses x matches 're'
// ?? false with the coalesce on the pattern side. Hoist that regexp too.
func staticPattern(n ast.Node) (string, bool) {
	switch node := n.(type) {
	case *ast.StringNode:
		return node.Value, true
	case *ast.ConstantNode:
		s, ok := node.Value.(string)
		return s, ok
	case *ast.BinaryNode:
		if node.Operator == "??" {
			return staticPattern(node.Left)
		}
	}
	return "", false
}

func (c *compiler) matches(n *ast.BinaryNode) predicate {
	loc := n.Location()
	if source, ok := staticPattern(n.Right); ok {
		re, err := regexp.Compile(source)
		left := c.stringExpr(n.Left, loc)
		if _, literal := n.Right.(*ast.StringNode); literal {
			if err != nil {
				panic(err)
			}
			c.record(re)
		} else {
			// Preserve the original metadata. Errors from computed patterns must
			// still happen at execution time, after short-circuiting.
			c.node(n.Right)
			if err != nil {
				return func(f *frame) bool { left(f); f.loc = loc; panic(err) }
			}
		}
		return func(f *frame) bool { return re.MatchString(left(f)) }
	}
	left, right := beforeCall(c.operand(n.Left), n.Right), c.operand(n.Right)
	return func(f *frame) bool {
		x, y := left(f), right(f)
		f.loc = loc
		matched, err := regexp.MatchString(asString(y), asString(x))
		if err != nil {
			panic(err)
		}
		return matched
	}
}
