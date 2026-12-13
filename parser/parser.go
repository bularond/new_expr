// Package parser exposes the parser used by Compile.
package parser

import (
	"github.com/expr-lang/expr/conf"
	original "github.com/expr-lang/expr/parser"
)

type Tree = original.Tree

func Parse(input string) (*Tree, error) { return original.Parse(input) }
func ParseWithConfig(input string, c *conf.Config) (*Tree, error) {
	return original.ParseWithConfig(input, c)
}
