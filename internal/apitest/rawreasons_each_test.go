package apitest

import (
	"slices"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/testmodel"
)

// TestRawReasonsInEachJoinOn: a per-owner read through a join entity holds
// that entity's Read conditions in its EachClause's JoinOn, where the scope
// puts them, and a raw one there read past nothing RawReasons reported.
func TestRawReasonsInEachJoinOn(t *testing.T) {
	raw := velox.ExprRaw[testmodel.Item]("middle's policy", "? > 0", It.Qty)
	st := velox.Statement{Each: &velox.EachClause{JoinOn: []velox.Predicate{velox.Predicate(raw)}}}
	if got := st.RawReasons(); !slices.Contains(got, "middle's policy") {
		t.Fatalf("RawReasons = %q; want it to hold the JoinOn's reason", got)
	}
}
