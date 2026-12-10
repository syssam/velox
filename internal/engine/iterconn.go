package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"sync"
	"sync/atomic"
	"time"
)

// This file refuses the statement that would wait forever for a pool's one
// connection: one made on the DB in the body of a loop over Iter, or in a
// Tx's fn, while the loop or the Tx holds the connection. A pool of one has
// one holder at a time, noted in config.connHold.
//
// The statement is told apart by its context, not by its goroutine, which Go
// does not name: a statement under the context the loop or the Tx was given,
// or under WithoutTx of fn's, is the holder's own, and is refused. Any other
// waits, as database/sql's does: a statement of another goroutine waits for
// the loop or the Tx to end. A statement of the holder's own goroutine under
// an unrelated context waits too, until its deadline: then its error says
// that the connection was held (heldHint). After heldWarnAfter of such a
// wait velox logs a warning (watchHeld), as one without a deadline would
// otherwise hang with nothing said.
//
// The holder is the DB's: another DB on the same *sql.DB (a second Open, or
// OpenConn with SQLConn) sees none, and waits. Finding the pool would cost
// those DBs a lookup in a process-wide table, for each statement.

var (
	// errIterConn is the error of a statement that waits for its own loop.
	errIterConn = errors.New("a statement inside a loop over Iter would wait forever for the one connection of the pool, which the loop holds; " +
		"collect the rows with All first, or run both in a Tx")
	// errTxConn is the error of a statement that waits for its own Tx.
	errTxConn = errors.New("a statement outside a Tx, under the context the Tx was given or WithoutTx of fn's, would wait forever for the one connection of the pool, which the Tx holds; " +
		"run it on the tx that fn was given, or after the Tx returns")
	// errHeld is joined to the error of a statement whose context ended while
	// it waited for a pool's one connection that an Iter or a Tx held.
	errHeld = errors.New("the pool's one connection was held by a loop over Iter or by a Tx while the statement waited; " +
		"a statement inside the loop or fn under another context waits until its deadline")
)

// heldWarnAfter is how long a statement waits for a pool's one connection,
// held by an Iter or a Tx of its DB, before watchHeld logs a warning.
var heldWarnAfter = 5 * time.Second

// heldWarning is what watchHeld logs.
const heldWarning = "velox: a statement has waited for the pool's one connection, which a Tx or a loop over Iter of its DB holds; " +
	"inside that Tx's fn or that loop it waits forever: run it on fn's tx, under fn's ctx, or after the loop"

// WithHeldWaitLimit makes a statement or Tx that has waited d for its pool's
// one connection, while a Tx or a loop over Iter of the DB holds it, fail
// with ErrConnHeld, in place of the warning. A d of 0 keeps the warning. A
// negative d panics.
func WithHeldWaitLimit(d time.Duration) Option {
	if d < 0 {
		panic(fmt.Sprintf("velox: WithHeldWaitLimit(%v): the limit must not be negative", d))
	}
	return Option{func(c *config) { c.HeldWaitLimit = d }}
}

// heldWatch watches a statement or BEGIN that may wait for the pool's one
// connection, which an Iter or a Tx of its DB holds under a context the
// statement's is not (waitsForConn refuses one under that context). When
// the connection is still held, and not by the statement's own loop, after
// heldWarnAfter it logs heldWarning with slog.Warn; on a DB with
// WithHeldWaitLimit's limit it instead ends the statement's wait at the
// limit, and wrap makes the error ErrConnHeld. A nil *heldWatch watches
// nothing: that of a statement while nothing holds the connection, which
// costs one atomic load.
type heldWatch struct {
	t      *time.Timer
	what   string                 // the entity or call watched, for the error
	failed atomic.Pointer[string] // the holder, once the limit ended the wait
	limit  time.Duration
	cancel context.CancelFunc // of the context watchHeld returned; nil without a limit

	mu      sync.Mutex // orders the timer's cancel against stopTimer
	stopped bool       // stopTimer ran: the timer cancels nothing after
}

// watchHeld returns ctx, or on a DB with a hold limit a context the watch
// cancels, and the watch of a statement or BEGIN on db of the entity named
// what. own reports whether a holder is the statement's own loop; nil for a
// statement with no loop.
func watchHeld(ctx context.Context, db *DB, what string, own func(*connHold) bool) (context.Context, *heldWatch) {
	if db.InTx || holder(db) == nil || !onePool(db) {
		return ctx, nil
	}
	w := &heldWatch{what: what, limit: db.Cfg.HeldWaitLimit}
	held := func() (string, bool) {
		h := holder(db)
		if h == nil || (own != nil && own(h)) {
			return "", false
		}
		if h.tx != nil {
			return "Tx", true
		}
		return "loop over Iter", true
	}
	if w.limit <= 0 {
		w.t = time.AfterFunc(heldWarnAfter, func() {
			if by, ok := held(); ok {
				slog.Warn(heldWarning, "entity", what, "waited", heldWarnAfter, "holder", by)
			}
		})
		return ctx, w
	}
	ctx, w.cancel = context.WithCancel(ctx)
	w.t = time.AfterFunc(w.limit, func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.stopped {
			return // Stop came too late to keep this from running
		}
		if by, ok := held(); ok {
			w.failed.Store(&by)
			w.cancel()
		}
	})
	return ctx, w
}

// watchStatement is watchHeld of st. It keeps no pointer to st, which Plain
// keeps on the stack.
func watchStatement(ctx context.Context, db *DB, st *Statement) (context.Context, *heldWatch) {
	if db.InTx || holder(db) == nil {
		return ctx, nil
	}
	what := ""
	if st.Entity != nil {
		what = st.Entity.Name
	}
	iter := st.iterCtx
	if iter == nil {
		return watchHeld(ctx, db, what, nil)
	}
	return watchHeld(ctx, db, what, func(h *connHold) bool { return sameCtx(h.caller, iter) })
}

// stop ends the watch of a statement, and its context; nil-safe.
func (w *heldWatch) stop() {
	w.stopTimer()
	w.release()
}

// stopTimer ends the watch, leaving its context live: a BEGIN's, which the
// transaction it began runs under; nil-safe. Once it returns, the timer
// cancels nothing: a callback already running has cancelled, or returns.
func (w *heldWatch) stopTimer() {
	if w == nil {
		return
	}
	w.t.Stop()
	w.mu.Lock()
	w.stopped = true
	w.mu.Unlock()
}

// timedOut reports whether the limit ended the wait; nil-safe.
func (w *heldWatch) timedOut() bool {
	return w != nil && w.failed.Load() != nil
}

// release cancels the watch's context, once nothing runs under it; nil-safe.
func (w *heldWatch) release() {
	if w != nil && w.cancel != nil {
		w.cancel()
	}
}

// wrap returns err, or, when the hold limit ended the wait, ErrConnHeld
// naming the holder, with err.
func (w *heldWatch) wrap(err error) error {
	if w == nil || err == nil {
		return err
	}
	if by := w.failed.Load(); by != nil {
		who := w.what
		if who == "" {
			who = "statement"
		}
		return fmt.Errorf("velox: %s: %w: the pool has one connection, which a %s of the DB holds, and it stayed held for %v; "+
			"inside that Tx's fn or that loop it waits forever: run it on fn's tx, under fn's ctx, or after the loop: %w", who, ErrConnHeld, *by, w.limit, err)
	}
	return err
}

// connHold is the holder of a pool's one connection: the context its Iter or
// Tx was given and, for a Tx, its frame.
type connHold struct {
	caller context.Context
	tx     *txFrame // nil for an Iter
}

// owns reports whether ctx is the holder's own: the context it was given, or
// WithoutTx of its fn's, either as a WithFilter filter is given it
// (unfiltered).
func (h *connHold) owns(ctx context.Context) bool {
	ctx = unfiltered(ctx)
	if sameCtx(ctx, h.caller) {
		return true
	}
	if n, ok := ctx.(noTxCtx); ok && h.tx != nil {
		return sameCtx(unfiltered(n.Context), &h.tx.ctx)
	}
	return false
}

// sameCtx reports whether a and b are the same context. == on two interfaces
// panics when their dynamic type cannot be compared, so the type is checked.
func sameCtx(a, b context.Context) bool {
	ta := reflect.TypeOf(a)
	return ta == reflect.TypeOf(b) && ta != nil && ta.Comparable() && a == b
}

// onePool reports whether db runs its statements on a pool of one connection.
// With replicas, a read may hold a replica's connection and leave the primary
// free. Not a method of DB, as the export data would then name *sql.DB.
func onePool(db *DB) bool {
	p, ok := db.pool.(*sql.DB)
	return ok && db.Rt == nil && p.Stats().MaxOpenConnections == 1
}

// holder is db's holder of its pool's one connection, or nil.
func holder(db *DB) *connHold {
	h, _ := db.Cfg.connHold.Load().(*connHold)
	return h
}

// waitsForConn is the error of a statement under ctx on db that would wait
// for the connection the holder of ctx holds; nil for any other. It is one
// atomic load unless the connection is held. Once ctx, or the context of the
// Tx that holds the connection, has ended, nothing would wait forever, as
// database/sql has rolled the Tx back: the error says the context ended, and
// matches its error.
func waitsForConn(ctx context.Context, db *DB) error {
	h := holder(db)
	if h == nil || db.InTx || !h.owns(ctx) || !onePool(db) {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("the statement's context ended: %w", err)
	}
	if h.tx != nil {
		if err := h.tx.ctx.Err(); err != nil {
			return fmt.Errorf("the context of the Tx whose fn this is ended: %w", err)
		}
		return errTxConn
	}
	return errIterConn
}

// heldHint joins errHeld to err when err is ctx's end and db's pool's one
// connection is held: the statement may have waited for its own loop or Tx.
func heldHint(ctx context.Context, db *DB, err error) error {
	if err == nil || ctx.Err() == nil || db.InTx || holder(db) == nil || !onePool(db) {
		return err
	}
	return errors.Join(err, errHeld)
}

// holdConn notes the Iter or Tx given caller (and tx, a Tx's frame) as the
// holder of db's one connection, and returns the note to give to
// releaseConn; nil, and no allocation, on any other pool.
func holdConn(caller context.Context, db *DB, tx *txFrame) *connHold {
	if !onePool(db) {
		return nil
	}
	h := &connHold{caller: caller, tx: tx}
	db.Cfg.connHold.Store(h)
	return h
}

// releaseConn lets go of h, only if it is still the note: by then another
// holder may hold the connection this one released.
func releaseConn(db *DB, h *connHold) {
	if h != nil {
		db.Cfg.connHold.CompareAndSwap(h, (*connHold)(nil))
	}
}

// readHeld is readRows, with the Iter's context noted as the holder of the
// pool's one connection while its loop runs.
func readHeld(db *DB, st *Statement, r Rows, read func(Rows) error) (readErr, rowsErr error) {
	if !st.iter || db.InTx || st.iterCtx == nil {
		return readRows(r, read)
	}
	defer releaseConn(db, holdConn(st.iterCtx, db, nil))
	return readRows(r, read)
}
