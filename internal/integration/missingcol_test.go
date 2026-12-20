package integration

import (
	"testing"

	"github.com/syssam/velox/internal/testmodel"
)

// TestMissingColumnFails: a statement that names a column the table does
// not have, as on a database not yet migrated, fails on every dialect. It
// does not read the column's name as text: SQLite takes a double-quoted
// name it cannot resolve for a string literal, so velox quotes names there
// with grave accents, which are only ever names.
func TestMissingColumnFails(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		tg.exec(t, "ALTER TABLE invoices DROP COLUMN paid_at")
		n, err := tg.db.Query[testmodel.Invoice]().Where(I.PaidAt.IsNull()).Count(ctx)
		if err == nil {
			t.Errorf("a Count filtered by the dropped column: %d rows, no error", n)
		}
		rows, err := tg.db.Query[testmodel.Invoice]().Columns(I.ID).Where(I.PaidAt.IsNull()).Limit(10).All(ctx)
		if err == nil {
			t.Errorf("a read filtered by the dropped column: %d rows, no error", len(rows))
		}
		if _, err := tg.db.Query[testmodel.Invoice]().Limit(10).All(ctx); err == nil {
			t.Error("a read of every column, the dropped one included: no error")
		}
		if _, err := tg.db.Update[testmodel.Invoice]().Set(I.PaidAt.SetNull()).Where(I.ID.EQ(1)).Exec(ctx); err == nil {
			t.Error("an update of the dropped column: no error")
		}
	})
}
