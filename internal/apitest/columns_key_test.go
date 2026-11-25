package apitest

import (
	"testing"

	"github.com/syssam/velox/internal/testmodel"
	"github.com/syssam/velox/untyped"
)

// TestColumnsReadTheKey: Columns and Omit read the primary key even when
// not named, as ent's Select reads the ID, so an entity read with them
// carries its key and its edge reads find its rows; before, its key was 0
// and QueryLines read the lines of sample 0. untyped's Columns does too.
func TestColumnsReadTheKey(t *testing.T) {
	db := sourceDB(t)
	S := testmodel.Samples
	for name, q := range map[string]func() (*testmodel.Sample, error){
		"Columns": func() (*testmodel.Sample, error) {
			return db.Query[testmodel.Sample]().Columns(S.Name).Limit(1).One(ctx)
		},
		"Omit": func() (*testmodel.Sample, error) {
			return db.Query[testmodel.Sample]().Omit(S.ID, S.Blob).Limit(1).One(ctx)
		},
	} {
		s, err := q()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if s.ID == 0 || s.Name != "a" {
			t.Errorf("%s: %+v, want its key and name", name, s)
		}
		wantLines(t, ctx, name, s, 2)
	}
	if !db.Query[testmodel.Sample]().Columns(S.Name).Reads(S.ID) {
		t.Error("Reads of the key under Columns: false")
	}
	row, err := untyped.Query(db, untyped.TableOf[testmodel.Sample]()).Columns(int(S.Name.I)).Limit(1).One(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s := row.(*testmodel.Sample); s.ID == 0 {
		t.Errorf("untyped Columns: %+v, want its key", s)
	}
}
