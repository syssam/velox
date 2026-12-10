package ddl

import (
	"testing"

	"github.com/syssam/velox"
)

// TestNormalizeTypeDecimalScale: a decimal with a precision and no scale is
// the form the server prints, with scale 0: MySQL's COLUMN_TYPE and
// PostgreSQL's format_type both say (p,0).
func TestNormalizeTypeDecimalScale(t *testing.T) {
	for _, c := range []struct {
		d       velox.Dialect
		in, out string
	}{
		{velox.MySQL, "decimal(10)", "decimal(10,0)"},
		{velox.MySQL, "numeric(12)", "decimal(12,0)"},
		{velox.Postgres, "numeric(10)", "numeric(10,0)"},
		{velox.Postgres, "decimal(10)", "numeric(10,0)"},
	} {
		if got := NormalizeType(c.d, c.in); got != c.out {
			t.Errorf("%v: NormalizeType(%q) = %q, want %q", c.d, c.in, got, c.out)
		}
	}
}
