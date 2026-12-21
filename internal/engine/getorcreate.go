package engine

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"unsafe"

	"github.com/syssam/velox/internal/dberr"
)

// GetOrCreateConflict is the conflict clause GetOrCreate's insert sends on
// db: cf on PostgreSQL and SQLite, whose ON CONFLICT (cols) DO NOTHING
// keeps the existing row and returns no row for it; none on MySQL, whose
// kept row counts 1 under clientFoundRows, as an inserted one does, so that
// a conflict there is the unique violation of a plain INSERT.
func GetOrCreateConflict(db *DB, cf *ConflictClause) *ConflictClause {
	if db.D == MySQL {
		return nil
	}
	return cf
}

// GetOrCreate is InsertQuery.GetOrCreate's work, and TableInsert's: it
// reads into the row of in at p the row whose cf.Columns hold p's values,
// or inserts p's row when there is none, and reports whether it inserted.
// s is the insert's setters and cf its conflict clause, as check resolved
// them; send is the insert's work inside the hooks, bound to the conflict
// clause GetOrCreateConflict returns.
//
// It reads, then inserts with the conflict resolved by keeping the existing
// row, then, when the insert kept one, reads again: one insert at most. A
// row the second read cannot see, which the Read conditions hide, fails
// with a *PolicyError, as an upsert whose conditions hide its row does.
func GetOrCreate(ctx context.Context, db *DB, in *EntityInfo, p unsafe.Pointer, s Setters, cf *ConflictClause, send func(ctx context.Context, db *DB, mu *MutationState) error) (bool, error) {
	if err := checkGetOrCreate(in, db.D, p, s, cf); err != nil {
		return false, err
	}
	tx := db.In(ctx)
	FillDefaults(in, p)
	for _, a := range s.Set {
		SetElem(fieldAddr(in, p, a.Column), a.Value)
	}
	// The first read takes p's values before the hooks. A key column one of
	// them fills, as a scope fills org_id, may hold NULL until then, and
	// NULL matches no row: the insert and the read after it, which take the
	// values as the hooks left them, decide. A NULL the hooks leave fails
	// before the insert is sent.
	if ps, err := keyConds(infoTable(in), in, p, cf); err == nil {
		if found, err := lookup(ctx, tx, in, p, ps, false); err != nil || found {
			return false, err
		}
	} else if !tx.HasHooks(in) {
		return false, err
	}
	var sent bool
	var n int64
	err := Insert(ctx, tx, in, s, []unsafe.Pointer{p}, GetOrCreateConflict(tx, cf), false, func(ctx context.Context, db *DB, mu *MutationState) error {
		sent = true
		if _, err := keyConds(infoTable(in), in, p, cf); err != nil {
			return err
		}
		err := send(ctx, db, mu)
		n = mu.Affected
		return err
	})
	var dup error
	switch {
	case err == nil && !sent:
		return false, fmt.Errorf("velox: %s: GetOrCreate: a hook did not run the insert", in.Name)
	case err == nil && n > 0:
		PutInserted(ctx, db, in, p, nil, 0, 0, Setters{})
		return true, nil
	case err == nil && n < 0:
		return false, fmt.Errorf("velox: %s: GetOrCreate: the driver did not report whether the insert wrote its row", in.Name)
	case err == nil:
		// ON CONFLICT DO NOTHING kept the existing row.
	case tx.D == MySQL && uniqueViolation(err):
		dup = err
	default:
		return false, err
	}
	// MySQL's REPEATABLE READ reads a transaction's snapshot, which may
	// predate the row another transaction committed; a locking read reads
	// the latest version.
	lock := tx.D == MySQL && tx.InTx
	// The key conditions take p's values as the hooks left them.
	ps, err := keyConds(infoTable(in), in, p, cf)
	if err != nil {
		return false, err
	}
	found, err := lookup(ctx, tx, in, p, ps, lock)
	if err != nil || found {
		return false, err
	}
	// The row the insert met, read past the policies: hidden, it is a
	// denial. Absent, the insert met a row this read cannot see at all --
	// deleted since, or, under PostgreSQL's REPEATABLE READ or
	// SERIALIZABLE, committed after this transaction's snapshot -- or, on
	// MySQL, its duplicate was another unique key's.
	ok, err := exists(ctx, tx, in, ps, lock)
	switch {
	case err != nil:
		return false, err
	case ok:
		return false, &PolicyError{Entity: in.Name, Op: OpInsert, Err: errHiddenGetOrCreate}
	case dup != nil:
		return false, dup
	}
	return false, fmt.Errorf("velox: %s: GetOrCreate: the insert met a row this transaction cannot read, deleted since or committed after its snapshot; run it again: %w", in.Name, ErrNotFound)
}

// errHiddenGetOrCreate is why a GetOrCreate whose insert met a row its
// reads cannot see fails.
var errHiddenGetOrCreate = errors.New("the existing row is hidden from this GetOrCreate")

// checkGetOrCreate refuses a GetOrCreate that cannot be told apart from
// another insert, before anything runs: one of no single row, without
// OnConflict's columns, with an upsert's update branch or another
// conflict target, with edge setters, or whose columns are no unique key.
func checkGetOrCreate(in *EntityInfo, d Dialect, p unsafe.Pointer, s Setters, cf *ConflictClause) error {
	switch {
	case IsBulk(s):
		return fmt.Errorf("velox: %s: GetOrCreate reads one row: InsertBulk has several", in.Name)
	case p == nil:
		return fmt.Errorf("velox: %s: GetOrCreate reads one row: start it with Insert, not InsertAll", in.Name)
	case cf == nil || len(cf.Columns) == 0:
		return fmt.Errorf("velox: %s: GetOrCreate needs OnConflict with the columns of a unique key, by which it finds the row", in.Name)
	case cf.updates() || cf.Ignore || cf.DoNothing || len(cf.Where) > 0:
		return fmt.Errorf("velox: %s: GetOrCreate keeps the existing row: Update, UpdateAll, UpdateSet, UpdateWhere and DoNothing do not go with it", in.Name)
	case cf.Constraint != "":
		return fmt.Errorf("velox: %s: GetOrCreate finds the row by OnConflict's columns: OnConstraint does not go with it", in.Name)
	case len(s.Edges) > 0:
		return fmt.Errorf("velox: %s: GetOrCreate takes no edge setter: a row it finds would not get the edges", in.Name)
	case d == MySQL && len(cf.TargetWhere) > 0:
		return fmt.Errorf("velox: %s: OnConflictWhere names a partial index, which MySQL does not have", in.Name)
	}
	if !uniqueKey(in, cf.Columns) {
		names := make([]string, len(cf.Columns))
		for i, c := range cf.Columns {
			names[i] = in.Columns[c].Name
		}
		return fmt.Errorf("velox: %s: GetOrCreate: OnConflict's columns %v are not the primary key or a unique index", in.Name, names)
	}
	return nil
}

// uniqueKey reports whether cols, in any order, are the columns of in's
// primary key or of one of its unique indexes.
func uniqueKey(in *EntityInfo, cols []int) bool {
	same := func(key []int) bool {
		if len(key) != len(cols) {
			return false
		}
		for _, c := range key {
			if !slices.Contains(cols, c) {
				return false
			}
		}
		return true
	}
	if same(in.PrimaryKey) {
		return true
	}
	return slices.ContainsFunc(in.Indexes, func(ix IndexInfo) bool { return ix.Unique && same(ix.Columns) })
}

// keyConds are the conditions of the row whose cf.Columns hold the values
// of the row of in at p, and cf.TargetWhere's. A NULL value matches no row
// of a unique key, so it is an error.
func keyConds(t Table, in *EntityInfo, p unsafe.Pointer, cf *ConflictClause) ([]Predicate, error) {
	ps := make([]Predicate, 0, len(cf.Columns)+len(cf.TargetWhere))
	for _, c := range cf.Columns {
		v, ok := plain(in.kit.Value(p, c))
		if !ok {
			return nil, fmt.Errorf("velox: %s: GetOrCreate: OnConflict's column %s holds NULL, which matches no row", in.Name, in.Columns[c].Name)
		}
		ps = append(ps, t.Pred(c, PredEQ, v))
	}
	return append(ps, cf.TargetWhere...), nil
}

// lookup reads into the row of in at p the row that meets ps, keyConds's
// conditions, as a query on db reads it: under the Read policy, the
// interceptors and the filters, which may hide it. lock makes it a locking
// read (ForShare). It reports whether it found the row.
func lookup(ctx context.Context, db *DB, in *EntityInfo, p unsafe.Pointer, ps []Predicate, lock bool) (bool, error) {
	q := QueryTable(db, infoTable(in)).Where(ps...)
	if lock {
		q = q.ForShare()
	}
	src, err := q.one(ctx)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	reflect.ValueOf(in.kit.Ptr(p)).Elem().Set(reflect.ValueOf(in.kit.Ptr(src)).Elem())
	return true, nil
}

// exists reports whether a row of in meets ps, keyConds's conditions, with
// no policy, interceptor or filter to hide it: what tells MySQL's duplicate
// on those columns from one on another unique key.
func exists(ctx context.Context, db *DB, in *EntityInfo, ps []Predicate, lock bool) (bool, error) {
	q := QueryTable(db.WithoutPolicy("velox: GetOrCreate tells a hidden row from another key's duplicate"), infoTable(in)).Where(ps...).columns(in.PrimaryKey...)
	q.st.unscoped = true
	if lock {
		q = q.ForShare()
	}
	_, err := q.one(ctx)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// uniqueViolation reports whether err is a violated unique key.
func uniqueViolation(err error) bool {
	ce, ok := dberr.As[*ConstraintError](err)
	return ok && ce.Kind == ConstraintUnique
}
