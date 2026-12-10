package migrate_test

import (
	"reflect"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/migrate"
)

// TestRenameColumnKeepsDescOpClassIndex: renaming a PostgreSQL column that a
// descending or operator-class index key names plans only the rename, not a
// drop and re-create of the index.
func TestRenameColumnKeepsDescOpClassIndex(t *testing.T) {
	t.Parallel()
	table := func(col string, ix migrate.Index) migrate.Table {
		return migrate.Table{
			Name:       "users",
			Columns:    []migrate.Column{{Name: "id", Type: "bigint"}, {Name: col, Type: "text"}},
			PrimaryKey: []string{"id"},
			Indexes:    []migrate.Index{ix},
		}
	}
	opts := migrate.DiffOptions{RenameColumns: map[migrate.ColumnRef]string{
		{Table: migrate.TableRef{Name: "users"}, Column: "a"}: "b",
	}}
	for _, tc := range []struct {
		name     string
		from, to migrate.Index
	}{
		{"desc",
			migrate.Index{Name: "users_x", Columns: []string{"a"}, Desc: []string{"a"}},
			migrate.Index{Name: "users_x", Columns: []string{"b"}, Desc: []string{"b"}}},
		{"opclass",
			migrate.Index{Name: "users_x", Columns: []string{"a"}, OpClass: map[string]string{"a": "text_pattern_ops"}},
			migrate.Index{Name: "users_x", Columns: []string{"b"}, OpClass: map[string]string{"b": "text_pattern_ops"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			from := &migrate.Schema{Dialect: velox.Postgres, Tables: []migrate.Table{table("a", tc.from)}}
			to := &migrate.Schema{Dialect: velox.Postgres, Tables: []migrate.Table{table("b", tc.to)}}
			wantLines(t, tc.name, diff(t, from, to, opts), []string{"rename-column users a b"})
			if !reflect.DeepEqual(from.Tables[0].Indexes[0], tc.from) {
				t.Errorf("Diff wrote through its from schema: index %+v, want %+v", from.Tables[0].Indexes[0], tc.from)
			}
		})
	}
}
