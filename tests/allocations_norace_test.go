//go:build !race

package expr_test

import (
	"testing"

	expr "github.com/bularond/new_expr"
	"github.com/bularond/new_expr/vm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The race detector deliberately discards random entries from sync.Pool.
// Test the allocation contract in regular builds and correctness in both.
func TestNoAllocationsAfterWarmup(t *testing.T) {
	env := hotEnv()
	for _, tc := range hotRules {
		t.Run(tc.name, func(t *testing.T) {
			p, err := expr.Compile(tc.code, expr.Env(contextEnv{}), expr.AsBool())
			require.NoError(t, err)
			allocs := testing.AllocsPerRun(1000, func() {
				result, err := expr.Run(p, env)
				if err != nil || result != true {
					t.Fatalf("got %v, %v", result, err)
				}
			})
			assert.Zero(t, allocs)
		})
	}
}

// A batch can read many fields from one large environment without an
// interface copy for each program.
func TestRunRefNoBoxing(t *testing.T) {
	type transfer struct {
		Country string
		Padding [720]byte
	}
	env := transfer{Country: "ES"}
	p, err := expr.Compile("Country == 'GB'", expr.Env(transfer{}), expr.AsBool())
	require.NoError(t, err)
	var machine vm.VM
	allocs := testing.AllocsPerRun(1000, func() {
		for range 32 {
			out, err := machine.RunRef(p, &env)
			if err != nil || out != false {
				t.Fatalf("got %v, %v", out, err)
			}
		}
	})
	assert.Zero(t, allocs)
}
