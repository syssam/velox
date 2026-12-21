package engine

import (
	"strings"
	"testing"
)

// TestExprValueSlotsMatchArgs: an expression whose value slots outnumber
// its arguments, or the reverse, is refused when it is made. Rendering read
// args by the value slots, so a missing one panicked there.
func TestExprValueSlotsMatchArgs(t *testing.T) {
	two := []ExprSlot{{Col: -1}, {Col: -1}}
	for _, args := range [][]any{{1}, {1, 2, 3}} {
		if _, err := newExpr("? + ?", two, args); err == nil || !strings.Contains(err.Error(), "values") {
			t.Errorf("two value slots, %d args: %v, want an error", len(args), err)
		}
	}
	if _, err := newExpr("? + ?", []ExprSlot{{Col: 0}, {Col: -1}}, []any{1}); err != nil {
		t.Errorf("a column and a value: %v", err)
	}
}
