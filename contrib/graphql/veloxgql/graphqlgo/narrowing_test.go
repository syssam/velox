package graphqlgo_test

import (
	"context"
	"strings"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/contrib/graphql/veloxgql"
)

// TestWithoutNarrowing: on a DB with veloxgql.WithoutNarrowing, a
// connection and an edge read every column, the ones the selection leaves
// out included, and the edge still batches: the same two statements as
// without it, through graphql-go and gqlgen alike.
func TestWithoutNarrowing(t *testing.T) {
	const q = `{ authors(first: 3) { edges { node { id posts(first: 2) { edges { node { id } } } } } } }`
	ctx := context.Background()
	servers := []struct {
		name string
		srv  func(*testing.T, *velox.DB) server
	}{
		{"graphqlgo", func(t *testing.T, db *velox.DB) server { return graphqlgoServer(t, db) }},
		{"gqlgenx", func(_ *testing.T, db *velox.DB) server { return gqlgenServer(db) }},
	}
	for _, s := range servers {
		for _, whole := range []bool{false, true} {
			name := s.name + "/narrowed"
			if whole {
				name = s.name + "/without"
			}
			t.Run(name, func(t *testing.T) {
				var opts []velox.Option
				if whole {
					opts = append(opts, veloxgql.WithoutNarrowing())
				}
				db, log := modelDB(t, opts...)
				if veloxgql.Narrows(db) == whole {
					t.Fatalf("Narrows is %v, want %v", whole, !whole)
				}
				out := s.srv(t, db)(t, ctx, q, nil)
				if !strings.Contains(out, `"posts":{"edges":[{"node":{"id":"11"}}`) {
					t.Fatalf("response %s", out)
				}
				st, _ := log.take()
				if len(st) != 2 {
					t.Fatalf("%d statements, want the page and one batch of posts: %q", len(st), st)
				}
				all := strings.Join(st, "\n")
				for _, col := range []string{`"name"`, `"title"`} {
					if strings.Contains(all, col) != whole {
						t.Errorf("WithoutNarrowing %v: reads %s: %v, want %v:\n%s", whole, col, !whole, whole, all)
					}
				}
			})
		}
	}
	if !veloxgql.Narrows(nil) {
		t.Error("Narrows(nil) is false")
	}
}
