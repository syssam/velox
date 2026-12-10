package gqlgraph

import (
	"context"
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/syssam/velox"
	"github.com/syssam/velox/untyped"
)

// TestReadOfPointerArgs: two callers' equal reads have one key though a
// Rewrite hook binds a new pointer for each: the key held its address, so
// their edges never batched.
func TestReadOfPointerArgs(t *testing.T) {
	sqlDB, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db := velox.Open(velox.SQLite, sqlDB, velox.WithRewrite(func(_ context.Context, st *velox.Statement) error {
		v := uint64(7)
		st.Where = append(st.Where, velox.Predicate(velox.ExprRaw[lookupRow]("test", "id = ?", &v)))
		return nil
	}))
	a, ok1 := readOf(context.Background(), db, untyped.TableOf[lookupRow]())
	b, ok2 := readOf(context.Background(), db, untyped.TableOf[lookupRow]())
	if !ok1 || !ok2 {
		t.Fatalf("no read: %v %v", ok1, ok2)
	}
	if a != b {
		t.Errorf("equal reads have different keys:\n%q\n%q", a, b)
	}
}

// TestArgValue: a pointer is its value, a nil pointer nil, and a value the
// driver's converter refuses is kept.
func TestArgValue(t *testing.T) {
	big, s := uint64(1<<63), "x"
	pbig := &big
	for _, c := range []struct {
		in, want any
	}{
		{&s, "x"},
		{(*string)(nil), nil},
		{nil, nil},
		{int32(3), int64(3)},
		{&pbig, big},
		{struct{ A int }{1}, struct{ A int }{1}},
	} {
		if got := argValue(c.in); got != c.want {
			t.Errorf("argValue(%#v) = %#v, want %#v", c.in, got, c.want)
		}
	}
}
