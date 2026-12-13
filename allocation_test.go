package expr_test

import (
	"testing"

	expr "github.com/bularond/new_expr"
	"github.com/bularond/new_expr/vm"
	original "github.com/expr-lang/expr"
	"github.com/stretchr/testify/require"
)

var hotRules = []struct{ name, code string }{
	{"date", "Time.Format('2006-01-02 15:04:05') >= '1973-01-01 00:00:00'"},
	{"suffix", "hasSuffix(First.Carrier, 'U')"},
	{"string joins", "First.Carrier + ':SU' in map(Segments[0].Flights, .Carrier + ':' + .Carrier)"},
	{"constant", "First.Carrier == 'SU'"},
	{"nested", "none(Segments, any(.Flights, .Carrier == 'FZ' && .Number >= 7000))"},
	{"map", "none(Segments, any(map(.Flights, .Terms != nil && .Terms.Bags != nil && .Terms.Bags.Weight > 20), #))"},
	{"stringer", "none(Segments, any(.Flights, .Origin.String() in ['LHR', 'DXB']))"},
	{"slice", "'DL' not in Carriers"},
	{"optional", "First.Terms?.Bags?.Weight == 8"},
	{"regex", "First.Carrier matches '^[A-Z]+$' ?? false"},
}

func hotEnv() *contextEnv {
	env := sample()
	// Use a normalized IATA code so strings.ToUpper in the test String
	// method does not contribute allocations to the evaluator benchmark.
	env.Segments[0].Flights[0].Origin = "LED"
	return env
}

func TestHotRules(t *testing.T) {
	env := hotEnv()
	for _, tc := range hotRules {
		t.Run(tc.name, func(t *testing.T) {
			compare(t, tc.code, env, expr.Env(contextEnv{}), expr.AsBool())
		})
	}
}

func BenchmarkRules(b *testing.B) {
	env := hotEnv()
	for _, tc := range hotRules {
		opts := []expr.Option{expr.Env(contextEnv{}), expr.AsBool()}
		ref, err := original.Compile(tc.code, opts...)
		require.NoError(b, err)
		native, err := expr.Compile(tc.code, opts...)
		require.NoError(b, err)
		b.Run(tc.name+"/VM", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if out, err := original.Run(ref, env); err != nil || out != true {
					b.Fatal(out, err)
				}
			}
		})
		b.Run(tc.name+"/Closure", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if out, err := expr.Run(native, env); err != nil || out != true {
					b.Fatal(out, err)
				}
			}
		})
	}
}

// BenchmarkLargeEnv isolates the cost of supplying the same struct to a
// compiled predicate. Both RunRef and the pre-boxed case expose a value
// (not a pointer) to expressions that access $env.
func BenchmarkLargeEnv(b *testing.B) {
	env := *hotEnv()
	p, err := expr.Compile("First.Number == 32", expr.Env(contextEnv{}), expr.AsBool())
	require.NoError(b, err)

	b.Run("Value", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if result, err := expr.Run(p, env); err != nil || result != true {
				b.Fatal(result, err)
			}
		}
	})
	b.Run("Preboxed", func(b *testing.B) {
		var boxed any = env
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if result, err := expr.Run(p, boxed); err != nil || result != true {
				b.Fatal(result, err)
			}
		}
	})
	b.Run("RunRef", func(b *testing.B) {
		var m vm.VM
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if result, err := m.RunRef(p, &env); err != nil || result != true {
				b.Fatal(result, err)
			}
		}
	})
}
