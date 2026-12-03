package integration

import (
	"fmt"
	"testing"

	"github.com/syssam/velox"
	tm "github.com/syssam/velox/internal/testmodel"
)

// seedTree makes environment 1 the root of a tree of depth levels below
// it, each environment with fanout children, with an index on parent_id
// and fresh statistics, and returns how many are below the root.
func seedTree(b *testing.B, tg target, fanout, depth int) int {
	b.Helper()
	tg.exec(b, "DROP TABLE IF EXISTS environments")
	tg.exec(b, "CREATE TABLE environments (id BIGINT PRIMARY KEY, name VARCHAR(64) NOT NULL, live BOOLEAN NOT NULL, secret BOOLEAN NOT NULL, project_id BIGINT NOT NULL, parent_id BIGINT)")
	tg.exec(b, "CREATE INDEX environments_parent_id ON environments (parent_id)")
	rows := []tm.Environment{{ID: 1, Name: "root", ProjectID: 1}}
	level := []int64{1}
	for range depth {
		var next []int64
		for _, p := range level {
			for range fanout {
				id := int64(len(rows) + 1)
				rows = append(rows, tm.Environment{ID: id, Name: fmt.Sprint(id), ProjectID: 1, ParentID: new(p)})
				next = append(next, id)
			}
		}
		level = next
	}
	for i := 0; i < len(rows); i += 500 {
		if err := tg.db.InsertAll(rows[i:min(i+500, len(rows))]).Exec(ctx); err != nil {
			b.Fatal(err)
		}
	}
	if tg.d == velox.MySQL {
		tg.exec(b, "ANALYZE TABLE environments")
	} else {
		tg.exec(b, "ANALYZE environments")
	}
	return len(rows) - 1
}

// BenchmarkTree reads every environment below the root, with the
// recursive Via's With, one statement, and with a loop of LoadEach of
// children, one statement a level, on each database: a bushy tree of
// 1110 rows, a binary one of 2046, and a chain of 50.
func BenchmarkTree(b *testing.B) {
	for _, tg := range targets(b, nil) {
		b.Run(tg.name, func(b *testing.B) {
			for _, c := range []struct{ fanout, depth int }{{10, 3}, {2, 10}, {1, 50}} {
				want := seedTree(b, tg, c.fanout, c.depth)
				name := fmt.Sprintf("fanout%d_depth%d", c.fanout, c.depth)
				q := tg.db.Query[tm.Environment]()
				b.Run(name+"/recursive", func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						es, err := q.Where(tm.Environments.ID.EQ(1)).With(tm.Environments.Descendants).Limit(1).MaxRows(want).All(ctx)
						if err != nil {
							b.Fatal(err)
						}
						if got, _ := es[0].Edges.Descendants.Get(); len(got) != want {
							b.Fatalf("got %d rows below, want %d", len(got), want)
						}
					}
				})
				b.Run(name+"/levels", func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						owners, err := q.Where(tm.Environments.ID.EQ(1)).Limit(1).All(ctx)
						if err != nil {
							b.Fatal(err)
						}
						got := 0
						for len(owners) > 0 {
							loaded, err := velox.LoadEach(ctx, q.MaxRows(want), tm.Environments.Children, owners)
							if err != nil {
								b.Fatal(err)
							}
							owners = owners[:0]
							for _, es := range loaded {
								owners = append(owners, es...)
							}
							got += len(owners)
						}
						if got != want {
							b.Fatalf("got %d rows below, want %d", got, want)
						}
					}
				})
			}
		})
	}
}
