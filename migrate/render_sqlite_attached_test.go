package migrate_test

import (
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/migrate"
)

// TestRenderSQLiteRebuildAttachedKeepsCounter: a rebuilt AUTOINCREMENT
// table of an attached database keeps its counter. The rebuild read and
// wrote main's sqlite_sequence, which holds no row of it: the next ID
// reused a deleted one.
func TestRenderSQLiteRebuildAttachedKeepsCounter(t *testing.T) {
	t.Parallel()
	db := openSQLite(t)
	for _, q := range []string{
		`ATTACH DATABASE ':memory:' AS aux`,
		`CREATE TABLE main.other (id integer NOT NULL PRIMARY KEY AUTOINCREMENT)`, // main gets a sqlite_sequence
		`CREATE TABLE aux.t (id integer NOT NULL PRIMARY KEY AUTOINCREMENT, a text NOT NULL)`,
		`INSERT INTO aux.t (a) VALUES ('x'), ('y')`,
		`DELETE FROM aux.t WHERE id = 2`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	table := func(aType string) *migrate.Schema {
		return &migrate.Schema{Dialect: velox.SQLite, Tables: []migrate.Table{{
			Schema: "aux", Name: "t",
			Columns:    []migrate.Column{{Name: "id", Type: "integer", Identity: true}, {Name: "a", Type: aType}},
			PrimaryKey: []string{"id"},
		}}}
	}
	from, to := table("text"), table("varchar(10)")
	runScripts(t, db, render(t, from, to, diff(t, from, to, migrate.DiffOptions{}), migrate.RenderOptions{}))
	if _, err := db.Exec(`INSERT INTO aux.t (a) VALUES ('z')`); err != nil {
		t.Fatal(err)
	}
	var id int
	if err := db.QueryRow(`SELECT max(id) FROM aux.t`).Scan(&id); err != nil || id != 3 {
		t.Errorf("the next ID is %d, %v; want 3, past the deleted 2", id, err)
	}
}
