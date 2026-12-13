// Package vm keeps the execution API used by Expr clients. A Program contains
// a closure tree. No instruction pointer or interpreter is involved in Run.
package vm

import (
	"errors"
	"fmt"
	"reflect"
	"sync"

	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/file"
)

// MemoryBudget limits the aggregate size of collections made in one run.
// Set it before using the package concurrently, as in expr-lang v1.16.5.
var MemoryBudget uint = 1_000_000

// Program holds a compiled expression. Copies share the immutable closures
// and metadata. Treat all fields, including Constants, as read-only.
type Program struct {
	// Bytecode and Arguments are accepted for disassembly of legacy programs.
	// They are empty for closures.
	Bytecode  []Opcode
	Arguments []int
	debug     *debugConfig
	Constants []any
	source    *file.Source
	node      ast.Node
	root      eval
	test      predicate // direct return path for statically boolean expressions
	locals    int
}

func (p *Program) Source() *file.Source { return p.source }
func (p *Program) Node() ast.Node       { return p.node }

// VM supports clients which keep a machine and call its Run method repeatedly.
// Scratch space belongs to each invocation, even when the same VM is shared.
type VM struct{}

func (*VM) Run(p *Program, env any) (any, error) { return Run(p, env) }

// Keeping intermediate fields and elements as Values is essential: calling
// Interface on an addressable struct copies the whole struct to the heap.
type eval func(*frame) reflect.Value
type predicate func(*frame) bool
type text func(*frame) string

type iteration struct {
	array reflect.Value
	index int
	acc   reflect.Value
}
type frame struct {
	env reflect.Value
	iteration
	vars      []reflect.Value
	headers   []reflect.Value // zeroed scratch space for aliased slice headers
	outputs   []any           // active list construction, see finishList
	loc       file.Location
	remaining uint
}

func (f *frame) reserve(n uint) {
	if n >= f.remaining {
		panic("memory budget exceeded")
	}
	f.remaining -= n
}

var frames = sync.Pool{New: func() any { return new(frame) }}

// Run evaluates an immutable program. The frame is reset on both success and
// panic, so the shared pool never retains an environment or a returned value.
func Run(p *Program, env any) (any, error) {
	return run(p, reflect.ValueOf(env))
}

// RunRef evaluates p against the value pointed to by ptr. It is equivalent
// to Run(p, *ptr) for a stable value, without copying a large struct into
// an interface up front. The caller must keep *ptr unchanged during the
// call. An explicit $env result or argument still exposes the value type.
func (*VM) RunRef(p *Program, ptr any) (any, error) {
	v := reflect.ValueOf(ptr)
	if v.Kind() != reflect.Pointer || v.IsNil() {
		return nil, errors.New("expected a non-nil pointer to the environment")
	}
	return run(p, unwrap(v.Elem()))
}

func run(p *Program, env reflect.Value) (result any, err error) {
	if p == nil {
		return nil, errors.New("program is nil")
	}
	if p.root == nil && p.test == nil {
		if len(p.Bytecode) > 0 {
			return nil, errors.New("invalid opcode")
		}
		return nil, nil
	}
	f := frames.Get().(*frame)
	f.env = env
	f.remaining = MemoryBudget
	if p.locals > cap(f.vars) {
		f.vars = make([]reflect.Value, p.locals)
	} else {
		f.vars = f.vars[:p.locals]
	}
	defer func() {
		if r := recover(); r != nil {
			e := &file.Error{Location: f.loc, Message: fmt.Sprint(r)}
			if cause, ok := r.(error); ok {
				e.Wrap(cause)
			}
			err = e.Bind(p.source)
			result = nil
		}
		clear(f.vars)
		*f = frame{vars: f.vars[:0], headers: f.headers}
		frames.Put(f)
	}()
	if p.test != nil {
		return p.test(f), nil
	}
	return box(p.root(f)), nil
}

func box(v reflect.Value) any {
	if !v.IsValid() {
		return nil
	}
	if v.Kind() == reflect.Bool && v.Type() == boolType {
		return v.Bool()
	}
	return v.Interface()
}

func unwrap(v reflect.Value) reflect.Value {
	for v.Kind() == reflect.Interface {
		v = v.Elem()
	}
	return v
}

func deref(v reflect.Value) reflect.Value {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		v = v.Elem()
	}
	return v
}

func isNil(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Interface, reflect.Slice:
		return v.IsNil()
	}
	return false
}

func boolean(v reflect.Value) bool {
	if v.Kind() == reflect.Bool && v.Type() == boolType {
		return v.Bool()
	}
	return box(v).(bool)
}

func asValue(test predicate) eval {
	return func(f *frame) reflect.Value { return reflect.ValueOf(test(f)) }
}

var (
	boolType   = reflect.TypeFor[bool]()
	stringType = reflect.TypeFor[string]()
	intType    = reflect.TypeFor[int]()
)
