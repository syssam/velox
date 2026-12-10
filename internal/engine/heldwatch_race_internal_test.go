package engine

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestHeldLimitNeverEndsABegunTx: the hold limit's timer may fire as BEGIN
// returns. The Tx then runs, or fails at BEGIN with ErrConnHeld; the timer
// never rolls back a Tx fn already runs in.
func TestHeldLimitNeverEndsABegunTx(t *testing.T) {
	db, err := Connect("sqlite", "file:heldbegun?mode=memory", []Option{WithHeldWaitLimit(20 * time.Microsecond)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := t.Context()
	other := &connHold{caller: context.Background(), tx: &txFrame{}}
	var ok, held, killed int
	var sample error
	for range 300 {
		// The note another Tx leaves between its COMMIT and its deferred
		// releaseConn: the connection is free, the note still names it.
		db.Cfg.connHold.Store(other)
		began := false
		err := db.Tx(ctx, func(txCtx context.Context, tx *DB) error {
			began = true
			db.Cfg.connHold.CompareAndSwap(other, (*connHold)(nil))
			time.Sleep(200 * time.Microsecond)
			_, err := tx.RawExec(txCtx, "test", "SELECT 1", nil)
			return err
		})
		db.Cfg.connHold.CompareAndSwap(other, (*connHold)(nil))
		switch {
		case err == nil:
			ok++
		case !began && errors.Is(err, ErrConnHeld):
			held++
		default:
			killed++
			sample = err
		}
	}
	t.Logf("ok=%d begin-refused=%d killed-after-begin=%d", ok, held, killed)
	if killed > 0 {
		t.Errorf("%d Tx whose BEGIN succeeded were cancelled by the hold timer; e.g. %v", killed, sample)
	}
}
