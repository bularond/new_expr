package fuzz

import (
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	expr "github.com/bularond/new_expr"
	original "github.com/expr-lang/expr"
)

// The upstream fuzz target tolerates many expected errors. Compare those
// errors too, including file positions and the rendered snippet.
func TestCorpusParity(t *testing.T) {
	examples, err := os.ReadFile("../../testdata/examples.txt")
	if err != nil {
		t.Fatal(err)
	}
	for corpusName, raw := range map[string]string{"fuzz": fuzzCorpus, "generated": string(examples)} {
		corpus := strings.Split(strings.TrimSpace(raw), "\n")
		env := NewEnv()
		for _, optimize := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/optimize=%t", corpusName, optimize), func(t *testing.T) {
				var rejected, failed, success, mismatches int
				for _, code := range corpus {
					options := []expr.Option{expr.Env(env), Func(), expr.Optimize(optimize)}
					reference, refErr := original.Compile(code, options...)
					program, err := expr.Compile(code, options...)
					if fmt.Sprint(refErr) != fmt.Sprint(err) {
						t.Errorf("compile %q: VM %v, closure %v", code, refErr, err)
						mismatches++
					} else if refErr != nil {
						rejected++
					} else {
						want, wantErr := original.Run(reference, env)
						got, gotErr := expr.Run(program, env)
						if fmt.Sprint(wantErr) != fmt.Sprint(gotErr) || !same(code, want, got) {
							t.Errorf("run %q: VM %#v %v, closure %#v %v", code, want, wantErr, got, gotErr)
							mismatches++
						} else if wantErr != nil {
							failed++
						} else {
							success++
						}
					}
				}
				t.Logf("total=%d compile_errors=%d runtime_errors=%d successes=%d differences=%d", len(corpus), rejected, failed, success, mismatches)
			})
		}
	}
}

func same(code string, want, got any) bool {
	if reflect.TypeOf(want) != reflect.TypeOf(got) {
		return false
	}
	if reflect.DeepEqual(want, got) {
		return true
	}
	// Map iteration order is undefined. The corpus also contains functions and
	// NaNs, which DeepEqual never considers equal even to themselves.
	if strings.HasPrefix(code, "keys(") || strings.HasPrefix(code, "values(") || strings.HasPrefix(code, "toPairs(") {
		return reflect.DeepEqual(multiset(want), multiset(got))
	}
	return fmt.Sprintf("%#v", want) == fmt.Sprintf("%#v", got)
}

func multiset(x any) []string {
	v := reflect.ValueOf(x)
	result := make([]string, v.Len())
	for i := range result {
		result[i] = fmt.Sprintf("%#v", v.Index(i).Interface())
	}
	sort.Strings(result)
	return result
}
