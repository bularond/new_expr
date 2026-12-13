// Package file shares source locations and error types with the Expr checker.
package file

import original "github.com/expr-lang/expr/file"

type (
	Source   = original.Source
	Location = original.Location
	Error    = original.Error
)

func NewSource(content string) *Source { return original.NewSource(content) }
