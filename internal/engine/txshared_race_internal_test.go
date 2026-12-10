package engine

import (
	"context"
	"errors"
	"sync"
	"testing"
)

// TestSharedTxBreakDoesNotRace: two goroutines that share a Tx, which is
// misuse, break it and run a statement at once. The statement's check of
// a broken Tx does not race the break; go test -race shows it.
func TestSharedTxBreakDoesNotRace(t *testing.T) {
	db, err := Connect("sqlite", "file:sharedbreak?mode=memory", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	_ = db.Tx(t.Context(), func(txCtx context.Context, tx *DB) error {
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			// What a savepoint whose ROLLBACK TO failed does.
			tx.breakOn(errors.New("boom"))
		}()
		go func() {
			defer wg.Done()
			_, _ = tx.RawExec(txCtx, "test", "SELECT 1", nil)
		}()
		wg.Wait()
		return nil
	})
}
