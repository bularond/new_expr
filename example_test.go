package expr_test

import (
	"fmt"

	expr "github.com/bularond/new_expr"
)

func ExampleCompile() {
	type Segment struct{ Carriers []string }
	type Env struct{ Segments []Segment }

	p, err := expr.Compile("none(Segments, 'XX' in .Carriers)", expr.Env(Env{}), expr.AsBool())
	if err != nil {
		panic(err)
	}
	env := &Env{Segments: []Segment{{Carriers: []string{"SU", "TK"}}}}
	for _, carrier := range []string{"TK", "XX"} {
		env.Segments[0].Carriers[1] = carrier
		result, err := expr.Run(p, env)
		if err != nil {
			panic(err)
		}
		fmt.Println(result)
	}
	// Output:
	// true
	// false
}
