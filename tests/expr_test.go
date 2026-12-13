package expr_test

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	expr "github.com/bularond/new_expr"
	"github.com/bularond/new_expr/ast"
	"github.com/bularond/new_expr/file"
	"github.com/bularond/new_expr/vm"
	"github.com/bularond/new_expr/vm/runtime"
	baseline "github.com/expr-lang/expr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type code string

func (x code) String() string { return strings.ToUpper(string(x)) }

type baggage struct{ Weight float64 }
type terms struct{ Bags *baggage }
type flight struct {
	Carrier string
	Origin  code
	Number  int
	Terms   *terms
	Data    [32]int
}
type segment struct{ Flights []flight }
type contextEnv struct {
	Segments []segment
	Carriers []string
	First    flight
	Transfer code
	Params   map[string]float64
	Limit    int64
	Unsigned uint64
	Time     time.Time
	Dynamic  any
	Flag     bool `expr:"enabled"`
}

func (e contextEnv) Eq(a fmt.Stringer, b string) bool     { return a.String() == b }
func (e contextEnv) Plus(a string, b fmt.Stringer) string { return a + b.String() }
func (e contextEnv) Label(s string, n int) string         { return fmt.Sprintf("%s%d", s, n) }

func sample() *contextEnv {
	f := flight{Carrier: "SU", Origin: "led", Number: 32, Terms: &terms{Bags: &baggage{Weight: 8}}}
	return &contextEnv{
		First: f, Segments: []segment{{Flights: []flight{f, {Carrier: "TK", Number: 1200}}}, {Flights: []flight{{Carrier: "EK", Number: 202}}}},
		Carriers: []string{"SU", "TK", "EK"}, Transfer: "led", Params: map[string]float64{"base": 123.5},
		Limit: 1<<53 + 1, Unsigned: math.MaxUint64, Flag: true, Dynamic: []any{"ok", true, nil}, Time: time.Unix(123456789, 0).UTC(),
	}
}

func compare(t *testing.T, input string, env any, options ...expr.Option) {
	t.Helper()
	ref, refErr := baseline.Compile(input, options...)
	require.NoError(t, refErr, input)
	want, wantErr := baseline.Run(ref, env)
	program, err := expr.Compile(input, options...)
	require.NoError(t, err, input)
	require.Empty(t, program.Bytecode)
	got, err := expr.Run(program, env)
	assert.Equal(t, fmt.Sprint(wantErr), fmt.Sprint(err), input)
	assert.Equal(t, want, got, input)
	assert.Equal(t, reflect.TypeOf(want), reflect.TypeOf(got), input)
}

func TestLanguage(t *testing.T) {
	env := sample()
	cases := []struct{ name, input string }{
		{"promoted access", "Segments[0].Flights[0].Terms.Bags.Weight == 8"},
		{"nested", "none(Segments, any(map(.Flights, { .Carrier in ['FZ','S7'] and .Number > 7000 }), #))"},
		{"value semantics", "findIndex(Segments[0].Flights, # == First)"},
		{"optional missing", "Segments[0].Flights[1].Terms?.Bags?.Weight ?? 0"},
		{"optional present", "First.Terms?.Bags?.Weight ?? 0"},
		{"alias and bool", "enabled && !false && First.Carrier in Carriers"},
		{"typed nil", "Segments[0].Flights[1].Terms == nil"},
		{"missing map key", "Params['missing'] == 0"},
		{"stringer", "Transfer.String() == 'LED' && First.Origin.String() in ['LED','MOW']"},
		{"operator", "Transfer == 'LED' && 'city:' + Transfer == 'city:LED'"},
		{"function", "Label(First.Carrier, First.Number)"},
		{"member method", "Time.Add(duration('1h')).Format('15:04')"},
		{"regex", "First.Carrier matches '^[A-Z]+$' && First.Carrier startsWith 'S'"},
		{"negative index", "Segments[-1].Flights[-1].Number"},
		{"slice", "Carriers[1:-1]"},
		{"open start", "Carriers[:2][0] == 'SU'"},
		{"open end", "Carriers[-2:]"},
		{"both bounds omitted", "Carriers[:]"},
		{"nil left operand", "nil != First.Terms"},
		{"field of local", "let f = First; f.Carrier"},
		{"predicates as values", "[!enabled, First.Carrier in Carriers, First.Carrier matches '^S', First.Carrier endsWith 'U']"},
		{"zero slice", "Carriers[5:9]"},
		{"dynamic", "Dynamic[0] ?? 'none'"},
		{"coalesce and conditional", "enabled ? (Dynamic[2] ?? 'none') : 'ignore'"},
		{"short circuit", "enabled || Segments[100].Flights[0].Number == 0"},
		{"mixed numbers", "Params.base * 2 / 4 + 5 % 2 - 2^3"},
		{"large integer", "Limit > 9007199254740992"},
		{"unsigned max", "Unsigned == -1"},
		{"short lookup", "any(['TK','SU'], # == First.Carrier)"},
		{"mixed lookup", "any(['TK',0,'SU','BA'], # == First.Carrier)"},
		{"computed lookup key", "none(['TK','SU','AA','AZ'], # == upper(First.Carrier))"},
		{"lookup with constant key", "any(['TK','SU','AA','AZ'], # == 'SU')"},
		{"lookup with local key", "let carrier = First.Carrier; any(['TK','SU','AA','AZ'], # == carrier)"},
		{"lookup depends on element", "any(['TK','SU','AA','AZ'], # == {SU: 'SU'}[#])"},
		{"constant lookup", "any(['TK','SU','AA','AZ'], {First.Carrier == # and # in Carriers})"},
		{"constant lookup missing", "none(['TK','BA','AA','AZ'], {# == First.Carrier and # in Carriers})"},
		{"constant lookup unmatched suffix", "any(['TK','SU','AA','AZ'], {First.Carrier == # and # == 'AA'})"},
		{"constant lookup duplicate", "any(['TK','SU','SU','AA'], {First.Carrier == #})"},
		{"constant lookup disjunction", "any(['TK','BA','AA','AZ'], {First.Carrier == # or # == 'AZ'})"},
		{"constant lookup nested", "any(Segments, any(['TK','SU','AA','AZ'], {First.Carrier == #}) && len(.Flights) > 1)"},
		{"named string", "Transfer == First.Origin"},
		{"variables", "let v = First.Number; let s = Segments; any(s, { any(.Flights, .Number == v) })"},
		{"collection ops", "map(filter(1..7, # % 2 == 0), # * 10)"},
		{"string joins", "First.Carrier + ':' + 'SU' in map(Segments[0].Flights, .Carrier + ':' + .Carrier)"},
		{"mapped non-string", "First.Number in map(Segments[0].Flights, .Number)"},
		{"mapped lookup", "First.Carrier in map(Segments, .Flights[0].Carrier)"},
		{"string joins miss", "'NO:SU' in map(Segments[0].Flights, .Carrier + ':' + .Carrier)"},
		{"string joins late error", "'SU' in map(Segments[0].Flights, .Terms.Bags.Weight == 8 ? .Carrier : 'miss')"},
		{"all", "all(Segments, { any(.Flights, .Number > 100) })"},
		{"one", "one(Segments, {len(.Flights) == 2})"},
		{"count booleans", "count([enabled, false, true])"},
		{"sum without mapper", "sum(1..4)"},
		{"reduce without initial value", "reduce(1..4, #acc * #)"},
		{"reduce singleton", "reduce(1..1, #acc + #)"},
		{"reduce empty", "reduce(2..1, #acc + #)"},
		{"count", "count(Segments, any(.Flights, .Origin.String() == 'LED'))"},
		{"reduce nested", "reduce(Segments, #acc + reduce(.Flights, #acc + .Number, 0) + #index, 0)"},
		{"sum", "sum(Segments, sum(.Flights, .Number))"},
		{"group", "groupBy(Segments[0].Flights, .Carrier)"},
		{"ascending order", "sortBy(Carriers, #, 'asc')"},
		{"order", "sortBy(Segments[0].Flights, .Number, 'desc')"},
		{"filter map first match", "map(filter(Segments[0].Flights, .Number > 100), .Carrier)[0]"},
		{"filter first miss", "filter(Carriers, # == 'XX')[0]"},
		{"filter last miss", "filter(Carriers, # == 'XX')[-1]"},
		{"filter last default", "last(filter(Carriers, # == 'XX')) ?? 'absent'"},
		{"find", "find(Carriers, # == 'TK')"},
		{"find last", "findLastIndex(Carriers, # contains 'K')"},
		{"nested reverse search", "map(Carriers, findLast(Carriers, true))"},
		{"reverse index miss", "map(Carriers, findLastIndex(Carriers, false))"},
		{"reverse search array", "[First.Carrier, findLast(Carriers, # == 'TK')]"},
		{"find missing", "find(Carriers, # == 'not-there')"},
		{"find nil order", "find(Carriers, # == 'not-there') < 'Z'"},
		{"find nil set", "find(Carriers, # == 'not-there') in ['A','']"},
		{"map", "{a: First.Number, b: [enabled, Params.base], ('c'): Transfer}"},
		{"map duplicate", "{a: First.Number, a: 999}"},
		{"index error", "Segments[2]"},
		{"nil access error", "Segments[0].Flights[1].Terms.Bags.Weight"},
		{"integer modulo error", "First.Number % (First.Number - 32)"},
		{"sort invalid order", "sortBy(Carriers, #, 'sideways')"},
		{"negative repeat", "repeat(First.Carrier, -1)"},
		{"bad date", "date('no date')"},
		{"budget", "1..1000001"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, optimize := range []bool{true, false} {
				compare(t, tc.input, env, expr.Env(contextEnv{}), expr.Operator("==", "Eq"), expr.Operator("+", "Plus"), expr.Optimize(optimize))
			}
		})
	}
}

func TestCompilerErrors(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		option      expr.Option
	}{
		{"unknown field", "Missing == 0", expr.AsBool()},
		{"unexpected result", "First.Carrier", expr.AsBool()},
		{"wrong args", "Label(1)", expr.AsAny()},
		{"index outside map or reduce", "any(['SU','TK'], # == Carriers[#index])", expr.AsBool()},
		{"invalid regex", "First.Carrier matches '['", expr.AsBool()},
		{"parse", "any(Segments,", expr.AsAny()},
		{"constant folding", "3 + 7 % 0", expr.AsInt()},
		{"disabled builtin", "len(Carriers)", expr.DisableBuiltin("len")},
		{"missing function implementation", "missing()", expr.Function("missing", nil, new(func() bool))},
		{"empty", "", expr.AsAny()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := []expr.Option{expr.Env(contextEnv{}), tc.option}
			_, refErr := baseline.Compile(tc.input, opts...)
			require.Error(t, refErr)
			p, err := expr.Compile(tc.input, opts...)
			assert.Nil(t, p)
			assert.EqualError(t, err, refErr.Error())
		})
	}
}

func TestReturnedError(t *testing.T) {
	cause := errors.New("cannot calculate")
	p, err := expr.Compile("ok && fail()", expr.Env(map[string]any{"ok": true}), expr.Function("fail", func(...any) (any, error) { return nil, cause }, new(func() bool)))
	require.NoError(t, err)
	_, err = expr.Run(p, map[string]any{"ok": true})
	var fe *file.Error
	assert.ErrorAs(t, err, &fe)
	assert.ErrorIs(t, err, cause)
}

func TestEagerMap(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		fail      bool
		wantCalls int
	}{
		{"eager map", "any(map(1..4, hit(#)), #)", true, 4},
		{"fused any", "any(map(1..4, hit(#) == true), #)", true, 4},
		{"fused none", "none(map(1..4, hit(#) == true), #)", true, 4},
		{"lazy any", "any(1..4, hit(#))", false, 1},
		{"no early exit in one", "one(1..4, hit(#))", true, 4},
		{"all after false", "all(map(1..4, not hit(#)), #)", true, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			cause := errors.New("fourth")
			hit := expr.Function("hit", func(args ...any) (any, error) {
				calls++
				if args[0] == 4 {
					return nil, cause
				}
				return true, nil
			}, new(func(int) bool))
			p, err := expr.Compile(tc.src, hit)
			require.NoError(t, err)
			got, err := expr.Run(p, nil)
			assert.Equal(t, tc.wantCalls, calls)
			if tc.fail {
				assert.ErrorIs(t, err, cause)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, true, got)
			}
		})
	}
}

func TestOptions(t *testing.T) {
	env := sample()
	for _, tc := range []struct {
		name   string
		option expr.Option
	}{
		{"int", expr.AsInt()}, {"float", expr.AsFloat64()}, {"int64", expr.AsInt64()}, {"kind", expr.AsKind(reflect.Float64)}, {"any", expr.AsAny()},
	} {
		t.Run(tc.name, func(t *testing.T) { compare(t, "Params.base + 2", env, expr.Env(env), tc.option) })
	}
}

func TestProgramCopyAndMetadata(t *testing.T) {
	const src = "Params['base'] * 1.5"
	env := sample()
	p, err := expr.Compile(src, expr.Env(env))
	require.NoError(t, err)
	ref, err := baseline.Compile(src, baseline.Env(env))
	require.NoError(t, err)
	type wrapper vm.Program
	copied := wrapper(*p)
	var machine vm.VM
	got, err := machine.Run((*vm.Program)(&copied), env)
	assert.NoError(t, err)
	assert.Equal(t, 185.25, got)
	assert.Equal(t, src, p.Source().Content())
	assert.IsType(t, &ast.BinaryNode{}, p.Node())
	assert.Equal(t, ref.Constants, p.Constants)
	assert.IsType(t, &runtime.Field{}, p.Constants[0])
	assert.Equal(t, ref.Disassemble(), p.Disassemble())
	assert.Equal(t, ref.Locations(), p.Locations())
}

func TestSharedProgram(t *testing.T) {
	p, err := expr.Compile("let num = First.Number; sum(Segments, count(.Flights, .Number == num))", expr.Env(contextEnv{}))
	require.NoError(t, err)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			env := sample()
			env.First.Number = i + 5000
			env.Segments[0].Flights[0].Number = i + 5000
			for j := 0; j < 100; j++ {
				got, err := vm.Run(p, env)
				if err != nil || got != 1 {
					t.Errorf("got %v, %v", got, err)
					return
				}
			}
		}()
	}
	wg.Wait()
}
