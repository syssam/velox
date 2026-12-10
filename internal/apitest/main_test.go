package apitest

import (
	"fmt"
	"os"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/testmodel"
)

// TestMain links every entity of testmodel for the conditions by name that
// the tests give in application code, as an application whose own code
// takes names from configuration does (ADR 0137, 0199): an entity's own
// table holds only the entities its behaviour names.
func TestMain(m *testing.M) {
	if err := velox.LinkEntities[testmodel.Invoice](); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	os.Exit(m.Run())
}
