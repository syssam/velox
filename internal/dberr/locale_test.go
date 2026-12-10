package dberr_test

import (
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/syssam/velox/internal/dberr"
	"github.com/syssam/velox/veloxtype"
)

// TestConstraintNameUnderAnotherLanguage: a MySQL server with
// lc_messages=de_DE reports a duplicate key in German; the kind comes from
// the number, and the key's name is still read.
func TestConstraintNameUnderAnotherLanguage(t *testing.T) {
	err := &mysql.MySQLError{Number: 1062, SQLState: [5]byte{'2', '3', '0', '0', '0'},
		Message: "Doppelter Eintrag 'a' für Schlüssel 'p.p_code_uq'"}
	ce := dberr.Constraint("P", err)
	if ce == nil || ce.Kind != veloxtype.ConstraintUnique {
		t.Fatalf("Constraint = %+v, want a unique violation", ce)
	}
	if ce.Constraint != "p_code_uq" {
		t.Errorf("Constraint name %q, want p_code_uq", ce.Constraint)
	}
}
