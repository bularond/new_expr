package vm

import (
	"fmt"
	"reflect"

	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/builtin"
	"github.com/expr-lang/expr/checker"
	"github.com/expr-lang/expr/file"
	rt "github.com/expr-lang/expr/vm/runtime"
)

var (
	stringerType = reflect.TypeFor[fmt.Stringer]()
	errorType    = reflect.TypeFor[error]()
)

// Use the environment's own equality overload when it has this exact
// signature. The method may normalize values or have side effects.
type stringerEqualer interface {
	EqS(fmt.Stringer, string) bool
}

// A static string type alone is insufficient. In particular, an optional
// chain, a missing dynamic key or a failed find can still produce nil.
func (c *compiler) definiteString(n ast.Node) bool {
	if n.Type() != stringType {
		return false
	}
	switch v := n.(type) {
	case *ast.StringNode, *ast.PointerNode:
		return true
	case *ast.IdentifierNode:
		_, local := c.vars[v.Value]
		field, _, _ := checker.FieldIndex(c.cfg.Types, v)
		return !local && field
	case *ast.MemberNode:
		field, _, _ := checker.FieldIndex(c.cfg.Types, v)
		return !optionalBase(v) && (field || v.Node.Type() == reflect.TypeFor[map[string]string]())
	case *ast.CallNode:
		method, _, _ := checker.MethodIndex(c.cfg.Types, v.Callee)
		return method && !optionalBase(v.Callee)
	}
	return false
}

// stringExpr lets a method result feed string comparisons and set lookups
// directly. Calling String, even on a named string, matters: it can normalize
// the value or have side effects.
func (c *compiler) stringExpr(node ast.Node, loc file.Location) text {
	if call, ok := node.(*ast.CallNode); ok {
		if fast := c.stringCall(call); fast != nil {
			return fast
		}
	}
	if m, ok := node.(*ast.MemberNode); ok && !optionalBase(m) && m.Node.Type() == reflect.TypeFor[map[string]string]() {
		if key, ok := m.Property.(*ast.StringNode); ok {
			base, name, at := c.node(m.Node), key.Value, m.Location()
			c.record(name)
			return func(f *frame) string {
				v := base(f)
				f.loc = at
				return box(v).(map[string]string)[name]
			}
		}
	}
	v := c.operand(node)
	return func(f *frame) string {
		x := v(f)
		f.loc = loc
		return asString(x)
	}
}

// A typed string result cannot carry the optional chain sentinel.
func optionalBase(node ast.Node) bool {
	switch n := node.(type) {
	case *ast.MemberNode:
		return n.Optional || optionalBase(n.Node)
	case *ast.CallNode:
		return optionalBase(n.Callee)
	case *ast.SliceNode:
		return optionalBase(n.Node)
	}
	return false
}

func (c *compiler) stringCall(call *ast.CallNode) text {
	m, ok := call.Callee.(*ast.MemberNode)
	if !ok || optionalBase(m.Node) || len(call.Arguments) != 0 || m.Node.Type() == nil || !m.Node.Type().Implements(stringerType) {
		return nil
	}
	ok, id, name := checker.MethodIndex(c.cfg.Types, m)
	if !ok || name != "String" {
		return nil
	}
	receiver, loc := c.node(m.Node), call.Location()
	c.record(&rt.Method{Name: name, Index: id})
	return func(f *frame) string {
		v := receiver(f)
		f.loc = loc
		if v.CanAddr() && v.Kind() != reflect.Pointer {
			return v.Addr().Interface().(fmt.Stringer).String()
		}
		return box(v).(fmt.Stringer).String()
	}
}

func arguments(f *frame, args []eval) []any {
	outer := f.outputs
	f.outputs = make([]any, 0, len(args))
	for _, arg := range args {
		v := box(arg(f))
		f.outputs = append(f.outputs, v)
	}
	return f.finishList(outer, len(args))
}

func (c *compiler) call(n *ast.CallNode) eval {
	if fast := c.stringCall(n); fast != nil {
		return func(f *frame) reflect.Value { return reflect.ValueOf(fast(f)) }
	}
	args := c.nodes(n.Arguments)
	loc := n.Location()
	if id, ok := n.Callee.(*ast.IdentifierNode); ok {
		if fn := c.cfg.Functions[id.Value]; fn != nil {
			return function(args, fn, loc)
		}
	}
	// Expr evaluates arguments before the callee. Only take a snapshot when
	// subsequent arguments or the callee can modify an earlier value.
	mutable := mayCall(n.Callee)
	for i := len(args) - 1; i >= 0; i-- {
		if mutable {
			args[i] = snapshot(args[i])
		}
		mutable = mutable || mayCall(n.Arguments[i])
	}

	var callee eval
	var method *methodCall
	var directEquality reflect.Type
	if ok, index, name := checker.MethodIndex(c.cfg.Types, n.Callee); ok {
		callee = environment
		receiver := reflect.TypeOf(c.cfg.Env)
		if m, ok := n.Callee.(*ast.MemberNode); ok {
			callee = c.node(m.Node)
			receiver = m.Node.Type()
		}
		c.record(&rt.Method{Index: index, Name: name})
		method = resolveMethod(receiver, index, name, n.Callee.Location())
		if _, root := n.Callee.(*ast.IdentifierNode); root && name == "EqS" && len(args) == 2 &&
			receiver != nil && receiver.Kind() == reflect.Struct && receiver.Implements(reflect.TypeFor[stringerEqualer]()) {
			directEquality = receiver
		}
	} else {
		callee = c.node(n.Callee)
	}
	return func(f *frame) reflect.Value {
		// Reserve position zero for an unbound method's receiver.
		var buf [5]reflect.Value
		values := buf[:1]
		if len(args)+1 > len(buf) {
			values = make([]reflect.Value, 1, len(args)+1)
		}
		for _, arg := range args {
			v := arg(f)
			if !v.IsValid() {
				v = reflect.Zero(reflect.TypeFor[any]())
			}
			values = append(values, v)
		}
		fn := callee(f)
		if fn == skipped {
			return fn
		}
		if directEquality != nil && fn.IsValid() && fn.Type() == directEquality && values[2].Type() == stringType {
			if a, ok := box(values[1]).(fmt.Stringer); ok {
				// The pointer method set contains the same value method. Avoid
				// copying an addressable environment into an interface.
				if fn.CanAddr() {
					fn = fn.Addr()
				}
				f.loc = loc
				return reflect.ValueOf(fn.Interface().(stringerEqualer).EqS(a, values[2].String()))
			}
		}
		if method != nil {
			f.loc = method.loc
			fn, values = method.bind(fn, values)
		} else {
			values = values[1:]
		}
		f.loc = loc
		out := fn.Call(values)
		if len(out) == 2 && out[1].Type() == errorType && !out[1].IsNil() {
			panic(out[1].Interface().(error))
		}
		return unwrap(out[0])
	}
}

// Cache method expressions instead of allocating a bound method at each call.
// A program checked against Env(T{}) can also be run with *T. Use the actual
// receiver's method table, including its (potentially different) indices.
type methodCall struct {
	index         int
	name          string
	loc           file.Location
	receiver, ptr reflect.Type
	fn, ptrFn     reflect.Value
}

func resolveMethod(t reflect.Type, index int, name string, loc file.Location) *methodCall {
	m := &methodCall{index: index, name: name, loc: loc}
	if t == nil || t.Kind() == reflect.Interface || index >= t.NumMethod() {
		return m
	}
	// A large unbound value receiver becomes a full extra copy in
	// reflect.Call's heap frame. Bound methods pass it indirectly.
	if t.Size() <= 2*reflect.TypeFor[uintptr]().Size() {
		m.receiver, m.fn = t, t.Method(index).Func
	}
	if t.Kind() != reflect.Pointer {
		ptr := reflect.PointerTo(t)
		if index < ptr.NumMethod() {
			m.ptr, m.ptrFn = ptr, ptr.Method(index).Func
		}
	}
	return m
}

func (m *methodCall) bind(receiver reflect.Value, args []reflect.Value) (reflect.Value, []reflect.Value) {
	if !receiver.IsValid() {
		panic(fmt.Sprintf("cannot fetch %v from %T", m.name, nil))
	}
	args[0] = receiver
	switch receiver.Type() {
	case m.receiver:
		return m.fn, args
	case m.ptr:
		return m.ptrFn, args
	}
	return receiver.Method(m.index), args[1:]
}

// function also handles registered functions, whose ...any argument slice
// may be retained by user code and must not be backed by a pooled frame.
func function(args []eval, fn *builtin.Function, loc file.Location) eval {
	if fast := fn.Fast; fast != nil {
		arg := args[0]
		if fn.Name == "len" {
			return func(f *frame) reflect.Value {
				v := arg(f)
				f.loc = loc
				switch v.Kind() {
				case reflect.Array, reflect.Slice, reflect.Map, reflect.String:
					return reflect.ValueOf(v.Len())
				}
				return reflect.ValueOf(fast(box(v)))
			}
		}
		return func(f *frame) reflect.Value {
			v := arg(f)
			f.loc = loc
			return reflect.ValueOf(fast(box(v)))
		}
	}
	if safe := fn.Safe; safe != nil {
		return func(f *frame) reflect.Value {
			values := arguments(f, args)
			f.loc = loc
			out, size, err := safe(values...)
			if err != nil {
				panic(err)
			}
			f.reserve(size)
			return reflect.ValueOf(out)
		}
	}
	run := fn.Func
	if run == nil {
		panic("function is nil")
	}
	return func(f *frame) reflect.Value {
		var values []any
		if len(args) != 0 {
			values = arguments(f, args)
		}
		f.loc = loc
		out, err := run(values...)
		if err != nil {
			panic(err)
		}
		return reflect.ValueOf(out)
	}
}
