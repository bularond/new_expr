package vm_test

import (
	"fmt"

	expr "github.com/bularond/new_expr"
	"github.com/bularond/new_expr/vm"
)

func ExampleVM_RunRef() {
	type Offer struct {
		Price int
		Tags  []string
	}
	program, err := expr.Compile("Price < 200 && 'direct' in Tags", expr.Env(Offer{}), expr.AsBool())
	if err != nil {
		panic(err)
	}

	var machine vm.VM
	offers := []Offer{{Price: 150, Tags: []string{"direct"}}, {Price: 220}}
	for i := range offers {
		ok, err := machine.RunRef(program, &offers[i])
		if err != nil {
			panic(err)
		}
		fmt.Println(ok)
	}
	// Output:
	// true
	// false
}
