package vm

import (
	"fmt"
	"reflect"

	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/conf"
	"github.com/expr-lang/expr/file"
	"github.com/expr-lang/expr/parser"
	rt "github.com/expr-lang/expr/vm/runtime"
)

// Compile builds one tree from the checked AST. None of the returned closures
// capture the compiler, the options or the compile-time environment.
func Compile(tree *parser.Tree, cfg *conf.Config) (p *Program, err error) {
	defer func() {
		if r := recover(); r != nil {
			p = nil
			err = fmt.Errorf("%v", r)
		}
	}()
	if cfg == nil {
		cfg = conf.CreateNew()
	}
	c := compiler{cfg: cfg, seen: make(map[any]bool), vars: make(map[string]int)}
	p = &Program{debug: diagnostics(cfg), source: tree.Source, node: tree.Node}
	if booleanResult(tree.Node) && (cfg.Expect == reflect.Invalid || cfg.Expect == reflect.Bool || cfg.Expect == reflect.Interface) {
		p.test = c.condition(tree.Node, tree.Node.Location(), false)
	} else {
		p.root = c.node(tree.Node)
		switch cfg.Expect {
		case reflect.Int:
			p.root = cast(p.root, rt.ToInt)
		case reflect.Int64:
			p.root = cast(p.root, rt.ToInt64)
		case reflect.Float64:
			p.root = cast(p.root, rt.ToFloat64)
		}
	}
	p.Constants, p.locals = c.constants, c.locals
	return p, nil
}

func cast[T any](child eval, convert func(any) T) eval {
	return func(f *frame) reflect.Value {
		input := box(child(f))
		f.loc = file.Location{}
		return reflect.ValueOf(convert(input))
	}
}

type compiler struct {
	cfg       *conf.Config
	vars      map[string]int
	locals    int
	constants []any
	seen      map[any]bool
}

// Consumers can inspect the runtime.Field and string key for expressions
// such as Params["price"]. Keep Expr's constant order and interning.
func (c *compiler) record(v any) {
	key := v
	switch v.(type) {
	case *rt.Field, *rt.Method:
		key = fmt.Sprint(v)
	}
	if key != nil && reflect.TypeOf(key).Comparable() && reflect.TypeOf(key).Kind() != reflect.Struct {
		if c.seen[key] {
			return
		}
		c.seen[key] = true
	}
	c.constants = append(c.constants, v)
}

func constant(x any) eval {
	v := reflect.ValueOf(x)
	return func(*frame) reflect.Value { return v }
}

func (c *compiler) literal(x any) eval {
	c.record(x)
	return constant(x)
}

func kind(n ast.Node) reflect.Kind {
	if t := n.Type(); t != nil {
		return t.Kind()
	}
	return reflect.Invalid
}

func (c *compiler) operand(n ast.Node) eval {
	e := c.node(n)
	switch kind(n) {
	case reflect.Pointer, reflect.Interface:
		return func(f *frame) reflect.Value { return deref(e(f)) }
	}
	return e
}

// Addressable values alias their parent. Preserve Expr's left-to-right
// value semantics when evaluating another operand may call user code.
func beforeCall(value eval, next ast.Node) eval {
	if !mayCall(next) {
		return value
	}
	return snapshot(value)
}

func snapshot(value eval) eval {
	return func(f *frame) reflect.Value {
		v := value(f)
		if v.CanAddr() {
			return reflect.ValueOf(box(v))
		}
		return v
	}
}

type callVisitor bool

func (v *callVisitor) Visit(node *ast.Node) {
	switch n := (*node).(type) {
	case *ast.CallNode:
		*v = true
	case *ast.BuiltinNode:
		// The optimizer can attach a second mapper outside Arguments.
		if n.Map != nil && !*v {
			ast.Walk(&n.Map, v)
		}
	}
}

func mayCall(node ast.Node) bool {
	var calls callVisitor
	if node != nil {
		ast.Walk(&node, &calls)
	}
	return bool(calls)
}

func (c *compiler) nodes(ns []ast.Node) []eval {
	args := make([]eval, len(ns))
	for i, n := range ns {
		args[i] = c.node(n)
	}
	return args
}

func (c *compiler) node(node ast.Node) eval {
	loc := node.Location()
	switch n := node.(type) {
	case *ast.NilNode:
		return constant(nil)
	case *ast.BoolNode:
		return constant(n.Value)
	case *ast.StringNode:
		return c.literal(n.Value)
	case *ast.ConstantNode:
		return c.literal(n.Value)
	case *ast.IntegerNode:
		// Typed function arguments can change the type of a numeric literal.
		if t, ok := numberTypes[kind(n)]; ok {
			return c.literal(reflect.ValueOf(n.Value).Convert(t).Interface())
		}
		return c.literal(n.Value)
	case *ast.FloatNode:
		if kind(n) == reflect.Float32 {
			return c.literal(float32(n.Value))
		}
		return c.literal(n.Value)
	case *ast.IdentifierNode:
		return c.identifier(n)
	case *ast.MemberNode:
		return c.member(n)
	case *ast.ChainNode:
		sub := c.node(n.Node)
		return func(f *frame) reflect.Value {
			v := sub(f)
			if v == skipped || isNil(v) {
				return reflect.Value{}
			}
			return v
		}
	case *ast.SliceNode:
		base := c.node(n.Node)
		var end eval
		if n.To != nil {
			end = c.node(n.To)
		}
		start := constant(0)
		if n.From != nil {
			start = c.node(n.From)
		} else {
			c.record(0)
		}
		return func(f *frame) reflect.Value {
			v := box(base(f))
			var to any
			if end != nil {
				to = box(end(f))
			} else {
				f.loc = loc
				to = rt.Len(v)
			}
			from := box(start(f))
			f.loc = loc
			return reflect.ValueOf(rt.Slice(v, from, to))
		}
	case *ast.PointerNode:
		switch n.Name {
		case "":
			return func(f *frame) reflect.Value { return f.item() }
		case "index":
			return func(f *frame) reflect.Value { return reflect.ValueOf(f.index) }
		case "acc":
			return func(f *frame) reflect.Value { return f.acc }
		}
		panic(fmt.Sprintf("unknown pointer %v", n.Name))
	case *ast.ClosureNode:
		return c.node(n.Node)
	case *ast.UnaryNode:
		child := c.operand(n.Node)
		switch n.Operator {
		case "+":
			return child
		case "-":
			return func(f *frame) reflect.Value {
				v := box(child(f))
				f.loc = loc
				return reflect.ValueOf(rt.Negate(v))
			}
		case "!", "not":
			return asValue(func(f *frame) bool {
				v := child(f)
				f.loc = loc
				return !boolean(v)
			})
		}
		panic(fmt.Sprintf("unknown operator (%v)", n.Operator))
	case *ast.BinaryNode:
		return c.binary(n)
	case *ast.BuiltinNode:
		return c.builtin(n)
	case *ast.CallNode:
		return c.call(n)
	case *ast.ConditionalNode:
		cond, yes, no := c.condition(n.Cond, loc, false), c.node(n.Exp1), c.node(n.Exp2)
		return func(f *frame) reflect.Value {
			if cond(f) {
				return yes(f)
			}
			return no(f)
		}
	case *ast.VariableDeclaratorNode:
		value := c.node(n.Value)
		prev, exists := c.vars[n.Name]
		slot := c.locals
		c.locals++
		c.vars[n.Name] = slot
		body := c.node(n.Expr)
		if exists {
			c.vars[n.Name] = prev
		} else {
			delete(c.vars, n.Name)
		}
		return func(f *frame) reflect.Value {
			// A let binding is a snapshot, even if a later call mutates the field.
			f.vars[slot] = reflect.ValueOf(box(value(f)))
			return body(f)
		}
	case *ast.ArrayNode:
		items := c.nodes(n.Nodes)
		c.record(len(items))
		return func(f *frame) reflect.Value {
			out := arguments(f, items)
			f.loc = loc
			f.reserve(uint(len(out)))
			return reflect.ValueOf(out)
		}
	case *ast.MapNode:
		type pair struct{ key, value eval }
		items := make([]pair, len(n.Pairs))
		for i, p := range n.Pairs {
			kv := p.(*ast.PairNode)
			items[i] = pair{c.node(kv.Key), c.node(kv.Value)}
		}
		c.record(len(items))
		return func(f *frame) reflect.Value {
			out := make(map[string]any, len(items))
			for _, kv := range items {
				key, v := box(kv.key(f)), box(kv.value(f))
				f.loc = loc
				k := key.(string)
				// v1.16.5 builds maps from the end, so the first duplicate wins.
				if _, exists := out[k]; !exists {
					out[k] = v
				}
			}
			f.loc = loc
			f.reserve(uint(len(items)))
			return reflect.ValueOf(out)
		}
	}
	panic(fmt.Sprintf("undefined node type (%T)", node))
}

var numberTypes = map[reflect.Kind]reflect.Type{
	reflect.Int:  intType,
	reflect.Int8: reflect.TypeFor[int8](), reflect.Int16: reflect.TypeFor[int16](),
	reflect.Int32: reflect.TypeFor[int32](), reflect.Int64: reflect.TypeFor[int64](),
	reflect.Uint: reflect.TypeFor[uint](), reflect.Uint8: reflect.TypeFor[uint8](),
	reflect.Uint16: reflect.TypeFor[uint16](), reflect.Uint32: reflect.TypeFor[uint32](),
	reflect.Uint64: reflect.TypeFor[uint64](), reflect.Float32: reflect.TypeFor[float32](),
	reflect.Float64: reflect.TypeFor[float64](),
}
