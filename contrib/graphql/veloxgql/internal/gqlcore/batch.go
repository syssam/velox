package gqlcore

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
)

// Table is an operation's table of groups. A group is rows one statement
// read (a page, a node lookup, a batch) or veloxgql.Batch was given: the
// first edge field resolved on any of its rows reads that edge for all of
// them, in one statement, and the others take their part of it. An adapter's
// reader keeps one for each root field (gqlgen) or operation (graphql-go),
// and one for each event of a subscription, so that requests never share
// one and a subscription's events let go of their rows. It is safe for
// concurrent use.
//
// No lock is held while a batch loads: a resolver that waits on a batch
// waits on its sync.Once alone, inside its source's Wait, and the batch's
// load may add groups. A
// waiter does not watch its own context's cancellation: it waits for the
// load, which runs under the first caller's context. When that context
// ends first, as a resolver's own timeout can make it, the load's error is
// not a live caller's: such a caller reads again (Batch).
type Table struct {
	mu sync.Mutex
	// rows maps a row, a *E in an any, to its group and its place in the
	// group's rows. The key compares the pointer and its type, so rows of
	// two entities never share one.
	rows map[any]member
	// selected are Selected's results, per field occurrence and type.
	selected map[selectionKey]*selection
}

// member is a row's group and its index in the group's rows.
type member struct {
	g *Group
	i int
}

// selectionKey is a field occurrence (Field.Key) and a GraphQL type.
type selectionKey struct {
	field any
	typ   string
}

// selection is Selected's result for a field occurrence, as the objects of
// a GraphQL type.
type selection struct {
	fields []string
	ok     bool
}

// Group is a set of rows that one statement read: pointers to its rows, of
// one entity.
type Group struct {
	rows []any
	mu   sync.Mutex
	// batches are the group's batches, per edge field occurrence
	// (Field.Key): two aliases are two occurrences.
	batches map[any][]*Batch
}

// Batch is one edge field's read for a group: its rows, read once, and its
// counts, read once, each with its error, which is every row's. A read that
// ended with its caller's context is read again by a caller whose context
// is live (live).
type Batch struct {
	key  any // what its callers share: the edge, their row scope…; comparable
	args any // its first caller's arguments

	mu    sync.Mutex // guards rows and count, which live makes and replaces
	rows  *load[any]
	count *load[[]int64]
}

// load is a value read once: the first caller reads it, and the others
// wait, inside their source's Wait, for its result.
type load[T any] struct {
	started, done atomic.Bool
	once          sync.Once
	v             T
	err           error

	mu       sync.Mutex
	released bool
	// unparks are the waiters' done functions, each made once-only: the
	// reader calls them when the read ends, and a waiter's own call is then
	// a no-op.
	unparks []func()
}

// get returns l's value, which read reads on the first call; a caller that
// finds the read started by another waits for it inside its source's Wait.
//
// The reader unparks the waiters when the read ends, before it returns and so
// before any is woken (see release): a waiter that unparked itself would
// count as parked until it was scheduled, and its wave would look idle for
// that long.
func (l *load[T]) get(ctx context.Context, read func() (T, error)) (T, error) {
	if !l.started.CompareAndSwap(false, true) && !l.done.Load() {
		unpark := sync.OnceFunc(wait(ctx))
		defer unpark()
		l.addWaiter(unpark)
	}
	l.once.Do(func() {
		defer l.release()
		defer l.done.Store(true)
		l.err = errPanicked
		l.v, l.err = read()
	})
	return l.v, l.err
}

// addWaiter has the reader call unpark when the read ends. After the read
// ended, the waiter unparks itself.
func (l *load[T]) addWaiter(unpark func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.released {
		l.unparks = append(l.unparks, unpark)
	}
}

// release unparks the waiters, once the read has ended, a panic included.
func (l *load[T]) release() {
	l.mu.Lock()
	l.released = true
	unparks := l.unparks
	l.unparks = nil
	l.mu.Unlock()
	for _, unpark := range unparks {
		unpark()
	}
}

// errPanicked is a batch's error when its load panicked: the resolver that
// ran it gets the panic, and the others this.
var errPanicked = errors.New("veloxgql: the batch of this edge panicked")

// NewTable returns a new, empty Table: a registered source's, for an
// operation or a root field.
func NewTable() *Table { return new(Table) }

// Add makes rows, without its nil rows, one group of ctx's table. A row
// already in a group moves to this one. Add does nothing when ctx has no
// table, or is in no field its source knows: there nothing batches, and a
// context kept long must not keep its rows.
func Add(ctx context.Context, rows []any) {
	if len(rows) == 0 {
		return
	}
	f, ok := FieldOf(ctx)
	t := f.Table
	if !ok || t == nil {
		return
	}
	rows = slices.DeleteFunc(slices.Clone(rows), nilRow)
	if len(rows) == 0 {
		return
	}
	g := &Group{rows: rows}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.rows == nil {
		t.rows = make(map[any]member, len(rows))
	}
	for i, x := range rows {
		t.rows[x] = member{g, i}
	}
}

// nilRow reports whether x is no row: nil, or a nil pointer.
func nilRow(x any) bool {
	if x == nil {
		return true
	}
	v := reflect.ValueOf(x)
	return v.Kind() == reflect.Pointer && v.IsNil()
}

// Find returns x's group, the group's rows and x's index in them; ok is
// false when t is nil or x is in no group.
func Find(t *Table, x any) (g *Group, rows []any, i int, ok bool) {
	if t == nil || x == nil {
		return nil, nil, 0, false
	}
	t.mu.Lock()
	m, ok := t.rows[x]
	t.mu.Unlock()
	if !ok {
		return nil, nil, 0, false
	}
	return m.g, m.g.rows, m.i, true
}

// Batch returns the group's batch of the edge field occurrence field (a
// Field.Key, comparable), which decides the batch's columns, for callers of
// key, a comparable value (the edge, the callers' row scope…), with the
// arguments args: a new one on the first call. Callers of different keys
// never share a batch. A caller of a batch's key whose args are not its
// first caller's (reflect.DeepEqual) gets nil: its read is not the batch's,
// and it reads alone.
func (g *Group) Batch(field, key, args any) *Batch {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, b := range g.batches[field] {
		if b.key == key {
			if !reflect.DeepEqual(b.args, args) {
				return nil
			}
			return b
		}
	}
	if g.batches == nil {
		g.batches = map[any][]*Batch{}
	}
	b := &Batch{key: key, args: args}
	g.batches[field] = append(g.batches[field], b)
	return b
}

// Rows returns the batch's rows, which load reads on the first call; the
// other calls wait for it, inside the Wait of ctx's source, and get its
// result.
func (b *Batch) Rows(ctx context.Context, load func() (any, error)) (any, error) {
	return live(ctx, &b.mu, &b.rows, load)
}

// Counts returns the batch's counts, which count reads on the first call;
// the other calls wait for it, inside the Wait of ctx's source, and get its
// result.
func (b *Batch) Counts(ctx context.Context, count func() ([]int64, error)) ([]int64, error) {
	return live(ctx, &b.mu, &b.count, count)
}

// live returns *slot's value, read by read on the first call. When the read
// failed with its reader's context, canceled or past its deadline, and
// ctx is live, the reader was another caller, whose context ended first:
// *slot is replaced by a new load, which this caller reads, once, and
// which later callers share. A nil *slot is made on the first call.
func live[T any](ctx context.Context, mu *sync.Mutex, slot **load[T], read func() (T, error)) (T, error) {
	mu.Lock()
	if *slot == nil {
		*slot = &load[T]{}
	}
	l := *slot
	mu.Unlock()
	v, err := l.get(ctx, read)
	if err == nil || ctx.Err() != nil || !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		return v, err
	}
	mu.Lock()
	if *slot == l {
		*slot = &load[T]{}
	}
	l = *slot
	mu.Unlock()
	return l.get(ctx, read)
}

// Selected returns compute's result for the field occurrence field (a
// Field.Key), as the objects of typ, computing it once per t. With a nil t
// it computes it each time.
func (t *Table) Selected(field any, typ string, compute func() ([]string, bool)) ([]string, bool) {
	if t == nil {
		return compute()
	}
	k := selectionKey{field, typ}
	t.mu.Lock()
	s := t.selected[k]
	t.mu.Unlock()
	if s != nil {
		return s.fields, s.ok
	}
	// Computed outside the lock, which Add and Find take: two callers may
	// both compute, and the first to store wins.
	fields, ok := compute()
	t.mu.Lock()
	defer t.mu.Unlock()
	if s := t.selected[k]; s != nil {
		return s.fields, s.ok
	}
	if t.selected == nil {
		t.selected = map[selectionKey]*selection{}
	}
	t.selected[k] = &selection{fields: fields, ok: ok}
	return fields, ok
}
