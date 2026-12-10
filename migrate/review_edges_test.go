package migrate_test

import (
	"context"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/syssam/velox"
	"github.com/syssam/velox/migrate"
)

// TestSchemaAtKeepsVeloxMigrationsUnderAnotherHistory: with the history in
// table hist, SchemaAt keeps a user's own table named velox_migrations;
// Inspect drops it by that literal name whatever the configured table is.
func TestSchemaAtKeepsVeloxMigrationsUnderAnotherHistory(t *testing.T) {
	t.Parallel()
	d := velox.SQLite
	fsys := dirOf(t, d, files("0001_a.sql",
		"CREATE TABLE a (id integer PRIMARY KEY);\nCREATE TABLE velox_migrations (id integer PRIMARY KEY);\n"))
	fsys["velox.json"] = &fstest.MapFile{Data: []byte(`{"version":1,"dialect":"sqlite","table":"hist"}`)}
	fsys = resum(t, fsys)
	scratch, _ := freshDB(t, d)
	s, err := migrate.SchemaAt(context.Background(), scratch, fsys, 1)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tb := range s.Tables {
		names = append(names, tb.Name)
	}
	if !slices.Equal(names, []string{"a", "velox_migrations"}) {
		t.Errorf("tables %v, want [a velox_migrations]", names)
	}
}

// TestSplitExecutableCommentQuotedEnd: a MySQL executable comment that holds
// "*/" in a string literal ends at its own "*/", not the literal's.
func TestSplitExecutableCommentQuotedEnd(t *testing.T) {
	t.Parallel()
	got, err := migrate.Split(velox.MySQL, "/*!50000 SELECT '*/' */;\nSELECT 1;\n")
	if err != nil {
		t.Fatalf("Split: %v", err)
	}
	want := []migrate.Piece{stmt("/*!50000 SELECT '*/' */", 1), stmt("SELECT 1", 2)}
	if !slices.Equal(got, want) {
		t.Errorf("Split = %+v, want %+v", got, want)
	}
}

// TestDiffDecimalLonePrecision: a model's decimal(10) against the
// decimal(10,0) the server reports is no change.
func TestDiffDecimalLonePrecision(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		d          velox.Dialect
		live, want string
	}{{velox.MySQL, "decimal(10,0)", "decimal(10)"}, {velox.Postgres, "numeric(10,0)", "numeric(10)"}} {
		tab := func(typ string) *migrate.Schema {
			return &migrate.Schema{Dialect: c.d, Tables: []migrate.Table{{
				Name:       "t",
				Columns:    []migrate.Column{{Name: "id", Type: "bigint"}, {Name: "x", Type: typ}},
				PrimaryKey: []string{"id"},
			}}}
		}
		if got := lines(diff(t, tab(c.live), tab(c.want), migrate.DiffOptions{})); len(got) != 0 {
			t.Errorf("%v: %s against %s: %q, want no change", c.d, c.want, c.live, got)
		}
	}
}
