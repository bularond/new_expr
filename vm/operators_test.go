package vm

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

// A three-way ordering (e.g. cmp.Compare) treats NaN differently from
// Go's relational operators. Expr requires the latter for every predicate.
func TestComparisonNaN(t *testing.T) {
	for _, op := range []string{"==", "!=", "<", "<=", ">", ">="} {
		t.Run(op, func(t *testing.T) {
			compare := comparison[float64](op)
			nan := math.NaN()

			assert.Equal(t, op == "!=", compare(nan, nan))
			assert.Equal(t, op == "!=", compare(nan, 0))
			assert.Equal(t, op == "!=", compare(0, nan))
		})
	}
}

func TestComparisonRejectsUnknownOperator(t *testing.T) {
	assert.PanicsWithValue(t, "unknown comparison", func() {
		comparison[int]("===")
	})
}
