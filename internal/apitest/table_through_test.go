package apitest

import (
	"context"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/fakeconn"
	"github.com/syssam/velox/internal/testmodel"
	"github.com/syssam/velox/internal/testmodel/actor"
	"github.com/syssam/velox/untyped"
)

// TestTableThrough: a two-edge Via reads through its middle entity, whose
// Read policy depends on the reader, so a read of it tells two readers
// apart where a read of the target does not; an edge read directly has
// none.
func TestTableThrough(t *testing.T) {
	db := openPolicied(velox.SQLite, &fakeconn.Exec{})
	dep, proj, env := untyped.TableOf[testmodel.Deployment](), untyped.TableOf[testmodel.Project](), untyped.TableOf[testmodel.Environment]()
	mid, ok := dep.Through(int(testmodel.Deployments.Project.I), proj)
	if !ok || mid.Info().Name != env.Info().Name {
		t.Fatalf("Through(project) = %v, %v; want Environment", mid.Info(), ok)
	}
	read := func(user string) string {
		q, _, err := untyped.Query(db, mid).Limit(1).SQL(actor.WithUser(context.Background(), user))
		if err != nil {
			t.Fatal(err)
		}
		return q
	}
	if read("viewer") == read("admin") {
		t.Error("the middle entity's read is one for two readers its policy tells apart")
	}
	if _, ok := dep.Through(int(testmodel.Deployments.Environment.I), env); ok {
		t.Error("an edge read directly has a table it reads through")
	}
}
