package vm

import (
	"io"
	"reflect"

	legacycompiler "github.com/expr-lang/expr/compiler"
	"github.com/expr-lang/expr/conf"
	"github.com/expr-lang/expr/file"
	"github.com/expr-lang/expr/parser"
	legacy "github.com/expr-lang/expr/vm"
)

// Only explicit diagnostic requests need the bytecode representation. Keep
// the type table but never keep the environment, visitors or constant methods.
type debugConfig struct {
	types            conf.TypesTable
	functions        conf.FunctionsTable
	mapEnv, optimize bool
	expectKind       reflect.Kind
}

func diagnostics(c *conf.Config) *debugConfig {
	return &debugConfig{c.Types, c.Functions, c.MapEnv, c.Optimize, c.Expect}
}
func (p *Program) listing() *legacy.Program {
	if p.debug != nil {
		d := p.debug
		config := &conf.Config{Types: d.types, Functions: d.functions, MapEnv: d.mapEnv, Optimize: d.optimize, Expect: d.expectKind}
		if program, err := legacycompiler.Compile(&parser.Tree{Source: p.source, Node: p.node}, config); err == nil {
			return program
		}
	}
	return &legacy.Program{Bytecode: p.Bytecode, Arguments: p.Arguments, Constants: p.Constants}
}
func (p *Program) Disassemble() string           { return p.listing().Disassemble() }
func (p *Program) DisassembleWriter(w io.Writer) { p.listing().DisassembleWriter(w) }
func (p *Program) Locations() []file.Location    { return p.listing().Locations() }
