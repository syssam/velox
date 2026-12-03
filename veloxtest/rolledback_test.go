package veloxtest_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/engine"
	"github.com/syssam/velox/internal/fakeconn"
	"github.com/syssam/velox/internal/testmodel"
	"github.com/syssam/velox/veloxtest"
)

// TestRolledBack: RolledBack's writes are seen inside it and gone after,
// also when fn ends the test with t.SkipNow (runtime.Goexit, as t.Fatal
// does), and the pool of one is free again afterwards.
func TestRolledBack(t *testing.T) {
	ctx := context.Background()
	db := veloxtest.Open(t, "sqlite", "", schemas)
	insert := func(ctx context.Context, tx *velox.DB) {
		t.Helper()
		if err := tx.Insert(&testmodel.Sample{Name: "a", Status: "new", When: time.Now(), Blob: []byte("b")}).Exec(ctx); err != nil {
			t.Fatal(err)
		}
		if n, err := tx.Query[testmodel.Sample]().Count(ctx); err != nil || n != 1 {
			t.Fatalf("inside: %d, %v", n, err)
		}
	}
	veloxtest.RolledBack(t, ctx, db, insert)
	t.Run("goexit", func(t *testing.T) {
		veloxtest.RolledBack(t, ctx, db, func(ctx context.Context, tx *velox.DB) {
			insert(ctx, tx)
			t.SkipNow()
		})
	})
	if n, err := db.Query[testmodel.Sample]().Count(ctx); err != nil || n != 0 {
		t.Errorf("after: %d samples, %v; want 0", n, err)
	}
}

// fatalRecorder records Fatalf instead of ending the test.
type fatalRecorder struct {
	testing.TB
	msg string
}

func (r *fatalRecorder) Helper() {}

func (r *fatalRecorder) Fatalf(format string, args ...any) { r.msg = fmt.Sprintf(format, args...) }

// TestRolledBackFailedRollback: a ROLLBACK that fails fails t, though the
// error Tx returns still wraps fn's own.
func TestRolledBackFailedRollback(t *testing.T) {
	e := &fakeconn.Exec{RollbackErr: errors.New("the disk is gone")}
	db := velox.OpenConn(velox.Postgres, engine.DriverConn(velox.Postgres, e))
	r := &fatalRecorder{TB: t}
	veloxtest.RolledBack(r, context.Background(), db, func(context.Context, *velox.DB) {})
	if !strings.Contains(r.msg, "the disk is gone") {
		t.Errorf("RolledBack with a failing ROLLBACK: Fatalf(%q), want the rollback's error", r.msg)
	}
}
