package engine_test

import (
	"fmt"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/engine"
)

// BenchmarkCacheHitParallel renders cache hits from every P at once: eight
// entities, each with a filtered, limited select, all held. A hit takes the
// cache's read lock, then collects the arguments. "shared" is one cache, as
// a DB has; "own" gives each goroutine a cache of its own, so no lock is
// shared: the bound a sharded cache could reach. Run with -cpu=1,4,8,16;
// ns/op is wall time per op across all goroutines.
func BenchmarkCacheHitParallel(b *testing.B) {
	const entities = 8
	sts := make([]*velox.Statement, entities)
	for i := range sts {
		in := *invInfo
		in.Table = fmt.Sprintf("invoices_%d", i)
		st := stmt(hOrg.EQ(int64(i)), hID.GT(10))
		st.Entity, st.Limit = &in, 50
		sts[i] = st
	}
	fill := func(b *testing.B, c *engine.RenderCache) {
		for _, st := range sts {
			if _, _, err := c.Get(velox.Postgres, st); err != nil {
				b.Fatal(err)
			}
		}
	}
	hits := func(b *testing.B, pb *testing.PB, c *engine.RenderCache) {
		for i := 0; pb.Next(); i++ {
			if _, _, err := c.Get(velox.Postgres, sts[i%entities]); err != nil {
				b.Error(err)
				return
			}
		}
	}
	b.Run("shared", func(b *testing.B) {
		var c engine.RenderCache
		fill(b, &c)
		b.ReportAllocs()
		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) { hits(b, pb, &c) })
	})
	b.Run("own", func(b *testing.B) {
		b.ReportAllocs()
		b.RunParallel(func(pb *testing.PB) {
			var c engine.RenderCache
			fill(b, &c) // eight misses, against millions of hits
			hits(b, pb, &c)
		})
	})
}
