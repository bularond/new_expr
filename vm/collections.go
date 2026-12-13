package vm

import (
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/builtin"
	"github.com/expr-lang/expr/file"
	rt "github.com/expr-lang/expr/vm/runtime"
)

func (c *compiler) builtin(n *ast.BuiltinNode) eval {
	switch n.Name {
	case "hasPrefix", "hasSuffix":
		match := strings.HasPrefix
		if n.Name == "hasSuffix" {
			match = strings.HasSuffix
		}
		left, right := beforeCall(c.node(n.Arguments[0]), n.Arguments[1]), c.node(n.Arguments[1])
		loc := n.Location()
		return asValue(func(f *frame) bool {
			x, y := left(f), right(f)
			f.loc = loc
			return match(asString(x), asString(y))
		})
	case "all", "any", "none", "one", "count":
		return c.quantifier(n)
	case "map", "filter":
		return c.transform(n)
	case "find", "findLast", "findIndex", "findLastIndex":
		return c.find(n)
	case "sum", "reduce":
		return c.reduce(n)
	case "groupBy", "sortBy":
		return c.by(n)
	}
	id, ok := builtin.Index[n.Name]
	if !ok {
		panic(fmt.Sprintf("unknown builtin %v", n.Name))
	}
	args, fn := c.nodes(n.Arguments), builtin.Builtins[id]
	if fn.Safe != nil {
		c.record(fn.Safe)
	}
	return function(args, fn, n.Location())
}

type loop func(*frame, reflect.Value, int) reflect.Value

// Save the outer iteration on the Go stack, including #index and #acc.
// An argument can replace a slice field while the loop is running. Snapshot
// the header once in that case. The elements still refer to the same array.
func iterate(source eval, n *ast.BuiltinNode, loc file.Location, body loop) eval {
	canMutate := mayCall(n.Map)
	for _, arg := range n.Arguments[1:] {
		canMutate = canMutate || mayCall(arg)
	}
	return func(f *frame) reflect.Value {
		a := source(f)
		f.loc = loc
		size := a.Len()
		if canMutate && a.CanAddr() && size > 0 {
			if a.Kind() == reflect.Slice {
				a = f.saveSlice(a)
				defer a.SetZero()
			} else {
				a = reflect.ValueOf(box(a))
			}
		}
		outer := f.iteration
		f.iteration = iteration{array: a}
		result := body(f, a, size)
		f.iteration = outer
		return result
	}
}

// A non-nil slot is still in use by an outer loop. Bound retained storage
// independently of the number of slice types a dynamic program encounters.
func (f *frame) saveSlice(a reflect.Value) reflect.Value {
	for _, slot := range f.headers {
		if slot.Type() == a.Type() && slot.IsNil() {
			slot.Set(a)
			return slot
		}
	}
	slot := reflect.New(a.Type()).Elem()
	slot.Set(a)
	if len(f.headers) < 8 {
		f.headers = append(f.headers, slot)
	}
	return slot
}

// Load # at the point of use. A call earlier in the predicate may have
// replaced this element, including the concrete value of an interface.
func (f *frame) item() reflect.Value {
	return unwrap(f.array.Index(f.index))
}

func identity(n ast.Node) bool {
	if body, ok := n.(*ast.ClosureNode); ok {
		n = body.Node
	}
	ptr, ok := n.(*ast.PointerNode)
	return ok && ptr.Name == ""
}

func (c *compiler) quantifier(n *ast.BuiltinNode) eval {
	loc := n.Location()
	input := n.Arguments[0]
	var test ast.Node
	if len(n.Arguments) == 2 {
		test = n.Arguments[1]
	}
	// any(map(xs,p),#) can consume booleans without building []any. Keep
	// evaluating the full map even after a match and charge the original size.
	loopNode := n
	eager := false
	if m, ok := input.(*ast.BuiltinNode); ok && m.Name == "map" && (test == nil || identity(test)) && booleanResult(m.Arguments[1]) {
		loopNode = m
		eager, loc, input, test = true, m.Location(), m.Arguments[0], m.Arguments[1]
	}
	source := c.node(input)
	check := predicate(func(f *frame) bool { f.loc = loc; return boolean(f.item()) })
	if test != nil {
		check = c.condition(test, n.Location(), false)
	}
	if !eager && (n.Name == "any" || n.Name == "none") {
		if indexed := c.indexed(input, test, check, n.Name == "none"); indexed != nil {
			return indexed
		}
	}
	if n.Name == "count" || n.Name == "one" {
		one := n.Name == "one"
		if one {
			c.record(1)
		}
		return iterate(source, loopNode, loc, func(f *frame, a reflect.Value, size int) reflect.Value {
			count := 0
			for i := 0; i < size; i++ {
				f.index = i
				if check(f) {
					count++
				}
			}
			if eager {
				f.loc = loc
				f.reserve(uint(size))
			}
			if one {
				return reflect.ValueOf(count == 1)
			}
			return reflect.ValueOf(count)
		})
	}
	// all stops on false, any and none stop on true.
	stop := n.Name != "all"
	empty := n.Name != "any"
	return iterate(source, loopNode, loc, func(f *frame, a reflect.Value, size int) reflect.Value {
		result := empty
		for i := 0; i < size; i++ {
			f.index = i
			if check(f) == stop {
				result = !empty
				if !eager {
					break
				}
			}
		}
		if eager {
			f.loc = loc
			f.reserve(uint(size))
		}
		return reflect.ValueOf(result)
	})
}

func (c *compiler) transform(n *ast.BuiltinNode) eval {
	source, body := c.node(n.Arguments[0]), c.node(n.Arguments[1])
	loc := n.Location()
	var filter eval
	if n.Name == "filter" {
		filter = body
		if n.Map != nil {
			body = c.node(n.Map)
		} else {
			body = func(f *frame) reflect.Value { return f.item() }
		}
	}
	return iterate(source, n, loc, func(f *frame, a reflect.Value, size int) reflect.Value {
		outer := f.outputs
		f.outputs = make([]any, 0, min(size, 64))
		count := 0
		for i := 0; i < size; i++ {
			f.index = i
			if filter != nil {
				match := filter(f)
				f.loc = loc
				if !boolean(match) {
					continue
				}
			}
			v := box(body(f))
			f.outputs = append(f.outputs, v)
			count++
		}
		f.loc = loc
		f.reserve(uint(count))
		return reflect.ValueOf(f.finishList(outer, count))
	})
}

func (c *compiler) find(n *ast.BuiltinNode) eval {
	source, match := c.node(n.Arguments[0]), c.node(n.Arguments[1])
	loc, throws := n.Location(), n.Throws
	last := n.Name == "findLast" || n.Name == "findLastIndex"
	result := eval(func(f *frame) reflect.Value { return f.item() })
	if n.Name == "findIndex" || n.Name == "findLastIndex" {
		result = func(f *frame) reflect.Value { return reflect.ValueOf(f.index) }
	} else if n.Map != nil {
		result = c.node(n.Map)
	}
	if throws {
		c.record(errors.New("reflect: slice index out of range"))
	}
	return iterate(source, n, loc, func(f *frame, a reflect.Value, size int) reflect.Value {
		for j := 0; j < size; j++ {
			i := j
			if last {
				i = size - 1 - j
				f.reverseGuard(true)
			}
			f.index = i
			v := match(f)
			f.loc = loc
			if boolean(v) {
				return result(f)
			}
		}
		if last {
			f.reverseGuard(false)
		}
		if throws {
			f.loc = loc
			panic(errors.New("reflect: slice index out of range"))
		}
		return reflect.Value{}
	})
}

func (c *compiler) reduce(n *ast.BuiltinNode) eval {
	loc, sum := n.Location(), n.Name == "sum"
	source := c.node(n.Arguments[0])
	var initial eval
	if len(n.Arguments) == 3 {
		initial = c.node(n.Arguments[2])
	}
	body := eval(func(f *frame) reflect.Value { return f.item() })
	var snapshotAcc bool
	if len(n.Arguments) >= 2 {
		body = c.node(n.Arguments[1])
		snapshotAcc = !sum && mayCall(n.Arguments[1])
	}
	return iterate(source, n, loc, func(f *frame, a reflect.Value, size int) reflect.Value {
		start := 0
		switch {
		case sum:
			f.acc = reflect.ValueOf(0)
		case initial != nil:
			f.acc = initial(f)
		default:
			f.acc = unwrap(a.Index(0))
			start = 1
		}
		for i := start; i < size; i++ {
			// #acc is the previous value, even if a call in the next
			// iteration changes the field or element it came from.
			if snapshotAcc && f.acc.CanAddr() {
				f.acc = reflect.ValueOf(box(f.acc))
			}
			f.index = i
			v := body(f)
			if sum {
				f.loc = loc
				v = reflect.ValueOf(rt.Add(box(v), box(f.acc)))
			}
			f.acc = v
		}
		return f.acc
	})
}

func (c *compiler) by(n *ast.BuiltinNode) eval {
	loc := n.Location()
	source := c.node(n.Arguments[0])
	var order eval
	if len(n.Arguments) == 3 {
		order = c.node(n.Arguments[2])
	} else if n.Name == "sortBy" {
		c.record("asc")
	}
	key := c.node(n.Arguments[1])
	if n.Name == "groupBy" {
		return iterate(source, n, loc, func(f *frame, a reflect.Value, size int) reflect.Value {
			groups := make(map[any][]any)
			for i := 0; i < size; i++ {
				f.index = i
				k := box(key(f))
				f.loc = loc
				groups[k] = append(groups[k], box(f.item()))
			}
			return reflect.ValueOf(groups)
		})
	}
	return iterate(source, n, loc, func(f *frame, a reflect.Value, size int) reflect.Value {
		desc := false
		if order != nil {
			direction := order(f)
			f.loc = loc
			switch asString(direction) {
			case "asc":
			case "desc":
				desc = true
			default:
				panic("unknown order, use asc or desc")
			}
		}
		sortable := &rt.SortBy{Desc: desc, Array: make([]any, size), Values: make([]any, size)}
		for i := 0; i < size; i++ {
			f.index = i
			sortable.Values[i] = box(key(f))
			sortable.Array[i] = box(f.item())
		}
		f.loc = loc
		sort.Sort(sortable)
		f.reserve(uint(size))
		return reflect.ValueOf(sortable.Array)
	})
}

// v1.16.5 leaves its reverse-loop guards below the value of findLast and
// findLastIndex. This becomes observable in list construction, e.g.
// map([1,2,3], findLast([5], true)) returns [5,true,5]. Preserve that
// behavior when a list is open, without allocating for standalone searches.
func (f *frame) reverseGuard(value bool) {
	if f.outputs != nil {
		f.outputs = append(f.outputs, value)
	}
}

func (f *frame) finishList(outer []any, count int) []any {
	cut := len(f.outputs) - count
	out := f.outputs[cut:]
	if outer != nil {
		outer = append(outer, f.outputs[:cut]...)
	}
	f.outputs = outer
	return out
}
