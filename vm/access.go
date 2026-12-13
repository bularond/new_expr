package vm

import (
	"fmt"
	"reflect"
	"slices"

	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/checker"
	"github.com/expr-lang/expr/file"
	rt "github.com/expr-lang/expr/vm/runtime"
)

// skipped propagates a short-circuited optional access only to the end of
// its chain. A regular nil in the same position can still cause an error.
type skippedChain struct{}

var skipped = reflect.ValueOf(skippedChain{})

func environment(f *frame) reflect.Value { return f.env }

func (c *compiler) identifier(n *ast.IdentifierNode) eval {
	name, loc := n.Value, n.Location()
	if slot, ok := c.vars[name]; ok {
		return func(f *frame) reflect.Value { return f.vars[slot] }
	}
	if name == "$env" {
		return environment
	}
	if c.cfg.MapEnv {
		c.record(name)
		return func(f *frame) reflect.Value {
			f.loc = loc
			return reflect.ValueOf(f.env.Interface().(map[string]any)[name])
		}
	}
	if ok, index, name := checker.FieldIndex(c.cfg.Types, n); ok {
		return c.field(environment, &rt.Field{Index: index, Path: []string{name}}, loc, false)
	}
	if ok, index, name := checker.MethodIndex(c.cfg.Types, n); ok {
		return c.method(environment, index, name, loc)
	}
	c.record(name)
	return func(f *frame) reflect.Value {
		f.loc = loc
		return reflect.ValueOf(rt.Fetch(box(f.env), name))
	}
}

func (c *compiler) method(base eval, index int, name string, loc file.Location) eval {
	m := &rt.Method{Index: index, Name: name}
	c.record(m)
	return func(f *frame) reflect.Value {
		v := base(f)
		f.loc = loc
		if v == skipped {
			return v
		}
		return reflect.ValueOf(rt.FetchMethod(box(v), m))
	}
}

func (c *compiler) member(n *ast.MemberNode) eval {
	types := c.cfg.Types
	if ok, index, name := checker.MethodIndex(types, n); ok {
		return c.method(c.node(n.Node), index, name, n.Location())
	}
	ok, index, name := checker.FieldIndex(types, n)
	if !ok {
		base, key := beforeCall(c.node(n.Node), n.Property), c.node(n.Property)
		optional, loc := n.Optional, n.Location()
		return func(f *frame) reflect.Value {
			v := base(f)
			if v == skipped || (optional && isNil(v)) {
				return skipped
			}
			k := key(f)
			f.loc = loc
			return fetch(v, k)
		}
	}
	// Collapse a.b.c to one pre-resolved path, including promoted fields.
	// Stop at optional access, local variables or a dynamic subscript.
	path := []string{name}
	for !n.Optional {
		switch parent := n.Node.(type) {
		case *ast.IdentifierNode:
			if _, local := c.vars[parent.Value]; local {
				break
			}
			if found, prefix, key := checker.FieldIndex(types, parent); found {
				field := &rt.Field{Index: slices.Concat(prefix, index), Path: slices.Concat([]string{key}, path)}
				return c.field(environment, field, parent.Location(), false)
			}
		case *ast.MemberNode:
			if found, prefix, key := checker.FieldIndex(types, parent); found {
				index = slices.Concat(prefix, index)
				path = slices.Concat([]string{key}, path)
				n = parent
				continue
			}
		}
		break
	}
	return c.field(c.node(n.Node), &rt.Field{Index: index, Path: path}, n.Location(), n.Optional)
}

func (c *compiler) field(base eval, field *rt.Field, loc file.Location, optional bool) eval {
	c.record(field)
	index := field.Index
	return func(f *frame) reflect.Value {
		v := base(f)
		if v == skipped || (optional && isNil(v)) {
			return skipped
		}
		f.loc = loc
		if !v.IsValid() {
			panic(fmt.Sprintf("cannot get %v from %T", field.Path[0], nil))
		}
		v = reflect.Indirect(v).Field(index[0])
		for i := 1; i < len(index); i++ {
			if v.Kind() == reflect.Pointer {
				if v.IsNil() {
					panic(fmt.Sprintf("cannot get %v from %v", field.Path[i], field.Path[i-1]))
				}
				v = v.Elem()
			}
			v = v.Field(index[i])
		}
		if !v.CanInterface() {
			v.Interface()
		} // preserve reflect's unexported field error
		return unwrap(v)
	}
}

// Preserve the element's type, including the zero value of missing map keys.
// Keep []Struct elements addressable until a value actually has to escape.
func fetch(v, key reflect.Value) reflect.Value {
	if v.IsValid() && v.Type().NumMethod() == 0 {
		switch v.Kind() {
		case reflect.Slice, reflect.Array, reflect.String:
			i := rt.ToInt(box(key))
			if i < 0 {
				i += v.Len()
			}
			return unwrap(v.Index(i))
		case reflect.Map:
			if !key.IsValid() {
				key = reflect.Zero(v.Type().Key())
			}
			entry := v.MapIndex(key)
			if !entry.IsValid() {
				entry = reflect.Zero(v.Type().Elem())
			}
			return unwrap(entry)
		}
	}
	return reflect.ValueOf(rt.Fetch(box(v), box(key)))
}
