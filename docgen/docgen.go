// Package docgen exposes Expr environment documentation for config editors.
package docgen

import original "github.com/expr-lang/expr/docgen"

type (
	Kind       = original.Kind
	Identifier = original.Identifier
	TypeName   = original.TypeName
	Context    = original.Context
	Type       = original.Type
)

var (
	Operators = original.Operators
	Builtins  = original.Builtins
)

func CreateDoc(env any) *Context { return original.CreateDoc(env) }
