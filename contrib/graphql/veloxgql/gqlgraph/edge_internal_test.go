package gqlgraph

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"
	"time"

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

// readWith is readOf of lookupRow on a SQLite DB whose Rewrite hook binds
// arg, the key of its read.
func readWith(t *testing.T, arg any) (string, bool) {
	t.Helper()
	sqlDB, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db := velox.Open(velox.SQLite, sqlDB, velox.WithRewrite(func(_ context.Context, st *velox.Statement) error {
		st.Where = append(st.Where, velox.Predicate(velox.ExprRaw[lookupRow]("test", "id IN (SELECT value FROM json_each(?))", arg)))
		return nil
	}))
	return readOf(context.Background(), db, untyped.TableOf[lookupRow]())
}

// failValuer is a driver.Valuer whose Value fails.
type failValuer struct{ n int }

func (failValuer) Value() (driver.Value, error) { return nil, errors.New("no value") }

// TestReadOfArgsDoNotCollide: two reads whose arguments differ have
// different keys, and two reads of one instant one key. Printed with %v,
// []string{"a b", "c"} and []string{"a", "b c"} were one key, so two callers
// whose policies bound them shared one batch; and one instant read twice
// was two keys, by its monotonic clock reading. An argument whose Value
// fails has no key: the caller reads alone.
func TestReadOfArgsDoNotCollide(t *testing.T) {
	a, _ := readWith(t, []string{"a b", "c"})
	b, _ := readWith(t, []string{"a", "b c"})
	if a == b {
		t.Errorf("different slices have one key: %q", a)
	}
	now := time.Now()
	c, _ := readWith(t, now)
	d, _ := readWith(t, now.Round(0))
	if c != d {
		t.Errorf("one instant has two keys:\n%q\n%q", c, d)
	}
	if _, ok := readWith(t, failValuer{1}); ok {
		t.Error("an argument whose Value fails has a key")
	}
}
