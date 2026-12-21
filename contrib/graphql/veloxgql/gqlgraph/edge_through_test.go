package gqlgraph_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/contrib/graphql/veloxgql/gqlgraph"
	"github.com/syssam/velox/untyped"
)

// tagViewerKey marks a context whose reader sees only the join rows of tag 1.
type tagViewerKey struct{}

// TestEdgeReadThroughEntity: an edge read through a join entity (or a Via's
// middle entity) is keyed by that entity's read too, so two callers whose
// contexts change only the middle read do not share a batch. The key read
// only the target, so the second caller took the first's rows.
func TestEdgeReadThroughEntity(t *testing.T) {
	sqlDB, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db := velox.Open(velox.SQLite, sqlDB, velox.WithRewrite(func(ctx context.Context, st *velox.Statement) error {
		if st.Entity.Table == "owner_tags" && ctx.Value(tagViewerKey{}) != nil {
			st.Where = append(st.Where, velox.Predicate(velox.ExprRaw[ownerTag]("test", "tag_id = 1")))
		}
		return nil
	}))
	owners, tags := untyped.TableOf[owner](), untyped.TableOf[tag]()
	const tagsEdge = 1
	plain, ok1 := gqlgraph.EdgeRead(context.Background(), db, owners, tagsEdge, tags)
	viewer, ok2 := gqlgraph.EdgeRead(context.WithValue(context.Background(), tagViewerKey{}, true), db, owners, tagsEdge, tags)
	if !ok1 || !ok2 {
		t.Fatalf("no read: %v %v", ok1, ok2)
	}
	if plain == viewer {
		t.Errorf("two callers the join entity's read tells apart have one key: %q", plain)
	}
	// An edge read directly is keyed by its target's read alone.
	const childrenEdge = 0
	a, _ := gqlgraph.EdgeRead(context.Background(), db, owners, childrenEdge, untyped.TableOf[child]())
	b, _ := gqlgraph.EdgeRead(context.WithValue(context.Background(), tagViewerKey{}, true), db, owners, childrenEdge, untyped.TableOf[child]())
	if a != b {
		t.Errorf("an edge read directly: two keys\n%q\n%q", a, b)
	}
}
