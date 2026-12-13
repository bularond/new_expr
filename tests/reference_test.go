package expr_test

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	expr "github.com/bularond/new_expr"
	"github.com/bularond/new_expr/vm"
	original "github.com/expr-lang/expr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Deliberately use non-standard equality so replacing the overload with a
// built-in string comparison would be observable. The concrete argument type
// must remain code, even when the environment is addressable.
type equalityEnv struct {
	Prefix  string
	Carrier code
	Labels  []code
	Number  int
}

func (e equalityEnv) EqS(a fmt.Stringer, b string) bool {
	if _, ok := a.(code); !ok {
		panic("changed argument type")
	}
	if b == "fail" {
		panic(errEquality)
	}
	return e.Prefix+a.String() == b
}

var errEquality = errors.New("invalid operand")

func TestRunRef(t *testing.T) {
	var machine vm.VM
	for _, source := range []string{
		"$env", "Carrier", "Carrier.String()", "Carrier == 'iata:SU'",
		"Carrier == 'SU'", "EqS(Carrier, 'fail')", "EqS(Carrier, Prefix + 'SU')",
		"any(Labels, # == 'iata:SU')", "let n = Number; n == 7", "Labels[9]",
		"none(Labels, .String() in ['EY', 'AF'])",
	} {
		t.Run(source, func(t *testing.T) {
			for _, optimize := range []bool{true, false} {
				env := equalityEnv{Prefix: "iata:", Carrier: "su", Labels: []code{"tk", "su"}, Number: 7}
				opts := []expr.Option{expr.Env(env), expr.Operator("==", "EqS"), expr.Optimize(optimize)}
				ref, err := original.Compile(source, opts...)
				require.NoError(t, err)
				p, err := expr.Compile(source, opts...)
				require.NoError(t, err)
				require.Equal(t, ref.Constants, p.Constants)
				for _, prefix := range []string{"iata:", "other:"} {
					env.Prefix = prefix
					want, refErr := original.Run(ref, env)
					got, runErr := machine.RunRef(p, &env)
					assert.Equal(t, fmt.Sprint(refErr), fmt.Sprint(runErr))
					assert.Equal(t, reflect.TypeOf(want), reflect.TypeOf(got))
					assert.Equal(t, want, got)
					if errors.Is(refErr, errEquality) {
						assert.ErrorIs(t, runErr, errEquality)
					}
					for _, x := range []any{env, &env} {
						expected, expectedErr := original.Run(ref, x)
						value, e := expr.Run(p, x)
						assert.Equal(t, fmt.Sprint(expectedErr), fmt.Sprint(e))
						assert.Equal(t, expected, value)
					}
				}
			}
		})
	}
}

func TestRunRefTypes(t *testing.T) {
	var m vm.VM
	p, err := expr.Compile("$env")
	require.NoError(t, err)
	for _, ptr := range []any{nil, (*int)(nil), 42} {
		_, err := m.RunRef(p, ptr)
		assert.ErrorContains(t, err, "non-nil pointer")
	}
	for _, v := range []any{nil, (*int)(nil), &equalityEnv{}, equalityEnv{}, map[string]any{"x": 3}, 42} {
		got, err := m.RunRef(p, &v)
		require.NoError(t, err)
		assert.Equal(t, v, got)
	}
	env := equalityEnv{Number: 3}
	got, err := m.RunRef(p, &env)
	require.NoError(t, err)
	env.Number = 4
	assert.Equal(t, 3, got.(equalityEnv).Number)
	_, err = m.RunRef(nil, &env)
	assert.EqualError(t, err, "program is nil")
}

func TestRunRefConcurrent(t *testing.T) {
	var m vm.VM
	p, err := expr.Compile("let n = Number; n == 42 && Carrier == 'iata:SU'", expr.Env(equalityEnv{}), expr.Operator("==", "EqS"))
	require.NoError(t, err)
	var group sync.WaitGroup
	for i := range 12 {
		group.Add(1)
		go func() {
			defer group.Done()
			env := equalityEnv{Prefix: "iata:", Carrier: "su", Number: 42 + i%2}
			for range 100 {
				v, err := m.RunRef(p, &env)
				if err != nil || v != (i%2 == 0) {
					t.Errorf("worker %d got %v %v", i, v, err)
					return
				}
			}
		}()
	}
	group.Wait()
}
