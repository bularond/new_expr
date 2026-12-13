package expr_test

import (
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	expr "github.com/bularond/new_expr"
	"github.com/bularond/new_expr/vm"
	original "github.com/expr-lang/expr"
	legacy "github.com/expr-lang/expr/vm"
	"github.com/stretchr/testify/require"
)

type compiledPair struct {
	code      string
	reference *legacy.Program
	closure   *vm.Program
}

func compilePair(t testing.TB, code string, env any) compiledPair {
	t.Helper()
	ref, err := original.Compile(code, original.Env(env))
	require.NoError(t, err, code)
	p, err := expr.Compile(code, expr.Env(env))
	require.NoError(t, err, code)
	return compiledPair{code, ref, p}
}

func checkPair[T any](t *testing.T, pair compiledPair, env T) {
	t.Helper()
	want, refErr := original.Run(pair.reference, env)
	got, err := expr.Run(pair.closure, env)
	if !reflect.DeepEqual(want, got) || fmt.Sprint(refErr) != fmt.Sprint(err) {
		t.Fatalf("%s with %#v: VM %#v (%v), closures %#v (%v)", pair.code, env, want, refErr, got, err)
	}
	var machine vm.VM
	got, err = machine.RunRef(pair.closure, &env)
	if !reflect.DeepEqual(want, got) || fmt.Sprint(refErr) != fmt.Sprint(err) {
		t.Fatalf("%s with %#v: VM %#v (%v), RunRef %#v (%v)", pair.code, env, want, refErr, got, err)
	}
}

func TestComparisonBoundaries(t *testing.T) {
	numbers := []any{
		int(-1), int8(-128), int16(256), int32(0), int64(1<<53 + 1), int64(math.MinInt64),
		// Exercise both operand orders for narrow unsigned integers. Include
		// values with identical low bits and distinct high bits.
		uint(1), uint(math.MaxUint), uint8(128), uint8(255), uint16(0), uint16(math.MaxUint16),
		uint32(256), uint32(math.MaxUint32), uint64(math.MaxUint64), int64(-1), int(32767),
		float32(1.5), float64(1 << 53), math.NaN(), math.Inf(1), math.Inf(-1),
		time.Second, time.Duration(0), nil, (*int)(nil),
	}
	type env struct{ A, B any }
	for _, op := range []string{"==", "!=", "<", "<=", ">", ">="} {
		t.Run(op, func(t *testing.T) {
			p := compilePair(t, "A "+op+" B", env{})
			for _, a := range numbers {
				for _, b := range numbers {
					checkPair(t, p, &env{a, b})
				}
			}
		})
	}
}

// Mutate input data while keeping the expression set and work per input
// bounded. These programs exercise the specialized closure paths.
func FuzzFilterParity(f *testing.F) {
	var cases []compiledPair
	for _, src := range []string{
		"none(Segments, any(.Flights, .Carrier in ['XX','TK'] && .Number > 99))",
		"any(Segments, any(map(.Flights, .Terms?.Bags?.Weight != nil && .Terms.Bags.Weight >= 8), #))",
		"any(['SU','TK','BA','FZ'], {First.Carrier == # && # in Carriers})",
		"First.Carrier + ':SU' in map(Segments[0].Flights, .Carrier + ':' + .Carrier)",
		"First.Origin.String() matches '^[A-Z]+$' ?? false",
		"Time.Format('2006-01-02 15:04:05') < '2026-12-01 12:45:00'",
		"First.Terms?.Bags?.Weight ?? 0",
		"Segments[-1].Flights[0].Carrier",
		"Unsigned >= Limit && Limit != 9007199254740992",
	} {
		cases = append(cases, compilePair(f, src, contextEnv{}))
	}
	f.Add("SU", int64(100), uint64(1<<53), uint8(0))
	f.Add("tk", int64(-1), uint64(math.MaxUint64), uint8(2))
	f.Add("", int64(math.MinInt64), uint64(0), uint8(4))
	f.Add("ТК", int64(0), uint64(1), uint8(8))
	f.Fuzz(func(t *testing.T, s string, n int64, u uint64, flags uint8) {
		if len(s) > 1024 {
			t.Skip()
		}
		env := sample()
		env.Limit, env.Unsigned = n, u
		env.Time = time.Unix(n, 0).UTC()
		env.First.Carrier = s
		env.First.Origin = code(s)
		env.First.Number = int(n)
		env.First.Terms.Bags.Weight = float64(n % 50)
		switch {
		case flags&1 != 0:
			env.First.Terms = nil
		case flags&2 != 0:
			env.First.Terms.Bags = nil
		}
		env.Segments[0].Flights[0] = env.First
		if flags&4 != 0 {
			env.Segments[0].Flights = nil
		}
		if flags&8 != 0 {
			env.Segments = nil
		}
		for _, pair := range cases {
			checkPair(t, pair, env)
		}
	})
}
