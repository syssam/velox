package apitest

import (
	"context"
	"slices"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/fakeconn"
	"github.com/syssam/velox/internal/testmodel"
)

// TestOptionsApplyInOrder: Options applies its options in the order given, so
// the first Around hook it holds is the outermost.
func TestOptionsApplyInOrder(t *testing.T) {
	var seen []string
	mark := func(name string) velox.Option {
		return velox.WithAround(func(ctx context.Context, _ *velox.Statement, next func(context.Context) error) error {
			seen = append(seen, name)
			return next(ctx)
		})
	}
	e := &fakeconn.Exec{}
	db := openFake(velox.SQLite, e, mark("before"), velox.Options(mark("a"), velox.Options(mark("b")), mark("c")), mark("after"))
	if _, err := db.Query[testmodel.Invoice]().Columns(I.ID).Limit(1).All(ctx); err != nil {
		t.Fatal(err)
	}
	if want := []string{"before", "a", "b", "c", "after"}; !slices.Equal(seen, want) {
		t.Errorf("hooks ran %v, want %v", seen, want)
	}
	openFake(velox.SQLite, e, velox.Options()) // none is a valid Option
}

// TestOptionsPanicsOnTheZeroOption: a zero Option in the list panics in the
// call to Options, not later in Open.
func TestOptionsPanicsOnTheZeroOption(t *testing.T) {
	defer func() {
		if got := recover(); got != "velox: Options: the zero Option" {
			t.Errorf("panic = %v, want the zero Option message", got)
		}
	}()
	velox.Options(velox.WithCallers(), velox.Option{})
	t.Error("Options did not panic")
}
