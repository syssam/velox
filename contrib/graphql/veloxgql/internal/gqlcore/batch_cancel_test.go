package gqlcore

import (
	"context"
	"testing"
)

// TestBatchFirstCallerCanceled: a batch whose first caller's context ended
// during the read fails that caller with its context's error, but a caller
// whose own context is live reads again rather than taking that error. The
// error was every caller's.
func TestBatchFirstCallerCanceled(t *testing.T) {
	g := &Group{}
	b := g.Batch(new(int), "k", nil)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	loads := 0
	read := func(ctx context.Context) func() (any, error) {
		return func() (any, error) {
			loads++
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return "rows", nil
		}
	}
	if _, err := b.Rows(gone, read(gone)); err == nil {
		t.Fatal("the canceled caller read rows")
	}
	live := context.Background()
	if v, err := b.Rows(live, read(live)); v != "rows" || err != nil {
		t.Errorf("the live caller: %v, %v; want rows", v, err)
	}
	if _, err := b.Counts(gone, func() ([]int64, error) { return nil, gone.Err() }); err == nil {
		t.Fatal("the canceled caller counted")
	}
	if c, err := b.Counts(live, func() ([]int64, error) { return []int64{1}, nil }); len(c) != 1 || err != nil {
		t.Errorf("the live caller's counts: %v, %v", c, err)
	}
	if loads != 2 {
		t.Errorf("%d reads of rows, want 2: the canceled one, then the live one's", loads)
	}
}
