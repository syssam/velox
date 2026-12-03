package apitest

import (
	"strconv"
	"testing"

	"github.com/syssam/velox/internal/testmodel"
	"github.com/syssam/velox/internal/testmodel/actor"
	ts "github.com/syssam/velox/internal/testmodel/schema"
	"github.com/syssam/velox/schema"
	"github.com/syssam/velox/veloxtest"
)

// BenchmarkInsert measures one Insert on SQLite: "plain" of an entity with
// no hooks and no setters, velox's shortest path, and "hooks" of a scoped
// Ticket, whose mixin's and own hooks, setters and policy run.
func BenchmarkInsert(b *testing.B) {
	db := veloxtest.Open(b, "sqlite", "", []schema.Interface{ts.Sample{}, ts.Line{}, ts.Invoice{}, ts.Item{}, ts.Ticket{}})
	b.Run("plain", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s := newSample("a")
			if err := db.Insert(&s).Exec(ctx); err != nil {
				b.Fatal(err)
			}
		}
	})
	hctx := actor.WithUser(actor.Org.With(ctx, 7), "admin")
	inv := testmodel.Invoice{Number: "bench", Data: []byte("d")}
	if err := db.Insert(&inv).Exec(hctx); err != nil {
		b.Fatal(err)
	}
	T := testmodel.Tickets
	n := 0 // titles are unique per organization, across every run
	b.Run("hooks", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			n++
			var tk testmodel.Ticket
			err := db.Insert(&tk).Set(T.Title.Set(strconv.Itoa(n)), T.Owner.Set("admin"), T.InvoiceID.Set(inv.ID)).Exec(hctx)
			if err != nil {
				b.Fatal(err)
			}
		}
	})
}
