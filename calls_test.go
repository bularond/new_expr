package expr_test

import (
	"errors"
	"testing"

	expr "github.com/bularond/new_expr"
	"github.com/bularond/new_expr/file"
	original "github.com/expr-lang/expr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEvalSyntaxError(t *testing.T) {
	const input = "1 + (2 *"
	_, want := original.Eval(input, nil)
	require.Error(t, want)

	result, err := expr.Eval(input, nil)

	assert.Nil(t, result)
	assert.EqualError(t, err, want.Error())
}

func TestFunctionError(t *testing.T) {
	cause := errors.New("unknown destination")
	env := map[string]any{
		"lookup": func(string) (int, error) { return 0, cause },
	}
	const input = "lookup('XXX')"
	t.Run("constant evaluated at compile time", func(t *testing.T) {
		p, err := expr.Compile(input, expr.Env(env), expr.ConstExpr("lookup"))

		assert.Nil(t, p)
		assert.ErrorIs(t, err, cause)
	})
	t.Run("ordinary call retains cause and location", func(t *testing.T) {
		programs := compilePair(t, input, env)
		_, want := original.Run(programs.reference, env)
		require.ErrorIs(t, want, cause)

		result, err := expr.Run(programs.closure, env)

		assert.Nil(t, result)
		assert.ErrorIs(t, err, cause)
		var located *file.Error
		assert.ErrorAs(t, err, &located)
		assert.EqualError(t, err, want.Error())
	})
}

// A Format method on another type must still receive its real argument.
type label string

func (l label) Format(prefix string) string { return prefix + string(l) }

func TestCallArguments(t *testing.T) {
	env := struct {
		Label label
		Print func(float32, int, string, bool, any) []any
	}{
		Label: "SU",
		Print: func(a float32, b int, c string, d bool, e any) []any {
			return []any{a, b, c, d, e}
		},
	}
	for _, tc := range []struct {
		name, src string
		want      any
	}{
		{"numeric conversion and nil", "Print(2, 3, 'A', true, nil)", []any{float32(2), 3, "A", true, nil}},
		{"user format method", "Label.Format('carrier:') == 'carrier:SU'", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pair := compilePair(t, tc.src, env)
			want, err := original.Run(pair.reference, env)
			require.NoError(t, err)
			require.Equal(t, tc.want, want)

			checkPair(t, pair, env)
		})
	}
}

func TestInvalidReceiver(t *testing.T) {
	type restricted struct{ private int }
	for _, tc := range []struct {
		name, src     string
		schema, input any
	}{
		{"nil environment field", "First.Carrier", contextEnv{}, nil},
		{"nil environment method", "Label('SU', 42)", contextEnv{}, nil},
		{"unexported field", "private", restricted{}, restricted{private: 5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pair := compilePair(t, tc.src, tc.schema)
			_, want := original.Run(pair.reference, tc.input)
			require.Error(t, want)

			got, err := expr.Run(pair.closure, tc.input)

			assert.Nil(t, got)
			assert.EqualError(t, err, want.Error())
		})
	}
}

// Only a literal invalid regexp is a compile error. A pattern computed
// by ConstExpr must be safe in a branch that is never taken.
func TestComputedPatterns(t *testing.T) {
	for _, tc := range []struct {
		name, pattern string
		skip, invalid bool
	}{
		{"match", "^SU$", false, false},
		{"miss", "^EK$", false, false},
		{"bad pattern", "[", false, true},
		{"skipped invalid pattern", "[", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]any{
				"skip":    tc.skip,
				"pattern": func() string { return tc.pattern },
			}
			const src = "skip || 'SU' matches pattern()"
			for _, optimize := range []bool{false, true} {
				opts := []expr.Option{expr.Env(env), expr.ConstExpr("pattern"), expr.Optimize(optimize)}
				ref, err := original.Compile(src, opts...)
				require.NoError(t, err)
				want, refErr := original.Run(ref, env)
				require.Equal(t, tc.invalid, refErr != nil)
				p, err := expr.Compile(src, opts...)
				require.NoError(t, err)

				got, err := expr.Run(p, env)

				assert.Equal(t, want, got)
				if tc.invalid {
					assert.EqualError(t, err, refErr.Error())
				} else {
					assert.NoError(t, err)
				}
			}
		})
	}
}

func TestStringLookup(t *testing.T) {
	type route struct{ Labels map[string]string }
	env := struct {
		Carrier string
		Routes  []route
		Codes   map[string]string
	}{
		Carrier: "SU",
		Routes:  []route{{}, {Labels: map[string]string{"city": "LED"}}},
		Codes:   map[string]string{"SU": "SU"},
	}
	for _, src := range []string{
		"Carrier == 'SU'",
		"let carrier = Carrier; carrier == 'SU'",
		"Carrier == Codes[Carrier]",
		"'LED' in map(Routes, .Labels.city)",
		"'' in map(Routes, .Labels.missing)",
		// The lookup key depends on #, so the predicate cannot be indexed
		// as if Codes[#] were a fixed field of the root environment.
		"any(['TK', 'SU', 'AA', 'AZ'], # == Codes[#])",
	} {
		t.Run(src, func(t *testing.T) {
			pair := compilePair(t, src, env)
			want, err := original.Run(pair.reference, env)
			require.NoError(t, err)
			require.Equal(t, true, want)

			checkPair(t, pair, env)
		})
	}
}
