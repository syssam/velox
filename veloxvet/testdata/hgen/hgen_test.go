package hgen

import (
	"testing"

	"github.com/syssam/velox"
)

// TestLeaf holds a second Descriptor of Leaf, in a test file: the check
// reads the package's own, so Persons' fact is the same in the test
// variant.
func TestLeaf(t *testing.T) {
	_ = velox.Descriptor[Leaf]{Table: "leaves", Columns: []velox.ColumnDescriptor{{Field: "ID", Name: "id"}}}
}
