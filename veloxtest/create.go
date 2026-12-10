package veloxtest

import (
	"context"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/engine"
)

// Create inserts a new E with the setters ss through db and returns it, as
// a test factory does: what no setter names is filled for the test. It
// fails t when the insert fails.
//
//	post := veloxtest.Create[gen.Post](t, ctx, db)
//	mine := veloxtest.Create(t, ctx, db, gen.Posts.AuthorID.Set(me.ID), gen.Posts.Title.Set("Hi"))
//
// The insert is db.Insert's, with its defaults, hooks, validators and
// policies. Before the hooks, each NOT NULL column that no setter names,
// that has no default and that holds its zero value gets a generated value:
// text and integers a number unique in the process, so a unique index holds;
// an enum its first value; a time now; bytes some text; any other value is
// left as it is. Each generated value passes the column's validators, or
// Create fails, naming the column to set. A hook's Fill replaces a
// generated value, so a scope's or a stamp's mixin fills its column as it
// does in the application, and a hook that checks a value sees one.
//
// After the hooks, each key of a required to-one relation that nothing set
// gets a new row of the relation's target, made the same way, inserted
// first. A nullable column, a column with a default and an optional
// relation stay unset. A setter's value is kept, zero or not: Set(0) stores
// 0.
//
// The rows are made in order, outside a transaction, so a failure can leave
// the related rows it made before. Wrap the test in RolledBack, or open a
// database for it, to keep them from other tests.
func Create[E any, PE velox.Entity[E]](t testing.TB, ctx context.Context, db *velox.DB, ss ...velox.Setter[E]) *E {
	t.Helper()
	x := new(E)
	if err := db.Insert(PE(x)).Set(ss...).Exec(engine.FactoryContext(ctx, engine.FullTable(PE(x)))); err != nil {
		t.Fatalf("veloxtest: Create: %v", err)
	}
	return x
}
