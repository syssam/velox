package engine

import (
	"context"
	"database/sql"
	"testing"

	"github.com/syssam/velox/internal/conn"
	"github.com/syssam/velox/internal/fakeconn"
)

// panicQuery panics on its first Query, as a broken driver might.
type panicQuery struct {
	f    *fakeconn.Exec
	done bool
}

func (p *panicQuery) Exec(ctx context.Context, q string, args []any) (conn.Result, error) {
	return p.f.Exec(ctx, q, args)
}

func (p *panicQuery) Begin(ctx context.Context, o sql.TxOptions) (conn.Executor, conn.Tx, error) {
	return p.f.Begin(ctx, o)
}

func (p *panicQuery) Query(ctx context.Context, q string, args []any) (conn.Rows, error) {
	if !p.done {
		p.done = true
		panic("driver bug")
	}
	return p.f.Query(ctx, q, args)
}

// TestVersionReadAfterPanic: a panic in the server version's read is not
// kept: the next write reads the version again.
func TestVersionReadAfterPanic(t *testing.T) {
	ex := &panicQuery{f: &fakeconn.Exec{Rows: [][]any{{"180000"}}}}
	db := OpenConn(Postgres, DriverConn(Postgres, ex), nil)
	func() {
		defer func() { _ = recover() }()
		_, _ = loadVersion(context.Background(), &db)
	}()
	if v, err := loadVersion(context.Background(), &db); err != nil || v != 180000 {
		t.Errorf("after a panicking read: %d, %v; slot %d", v, err, db.Cfg.version.Load())
	}
}
