// Package compiler builds closures for an already parsed Expr tree.
package compiler

import (
	"github.com/bularond/new_expr/vm"
	"github.com/expr-lang/expr/conf"
	"github.com/expr-lang/expr/parser"
)

func Compile(tree *parser.Tree, config *conf.Config) (*vm.Program, error) {
	return vm.Compile(tree, config)
}
