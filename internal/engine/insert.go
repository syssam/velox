package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"unsafe"
)

// MaxParams is each dialect's limit on the parameters of one statement.
func dialectMaxParams(d Dialect) int {
	if d == SQLite {
		return 32766
	}
	return 65535
}

// maxParams is the most parameters a statement on db may have: the
// dialect's limit, or WithMaxParams'.
func (db *DB) maxParams() int {
	if db.Cfg.MaxParams > 0 {
		return db.Cfg.MaxParams
	}
	return dialectMaxParams(db.D)
}

// checkUpsertClause refuses an upsert clause of entity in without the columns of
// a unique key, one that updates an Immutable column, one that updates on
// the join entity of a bidirectional edge, and an upsert of the row at one
// (nil for InsertAll, whose prepareMany refuses it) that sets the key of a
// bidirectional one-to-one edge, and one whose update branch writes such a key.
// It is not generic, so that every entity's InsertQuery does not compile it.
func checkUpsertClause(in *EntityInfo, cf *ConflictClause, one unsafe.Pointer) error {
	if len(cf.Columns) == 0 {
		return fmt.Errorf("velox: %s: an upsert needs OnConflict with the columns of a unique key", in.Name)
	}
	if one != nil && len(in.bidiKeys) > 0 {
		if err := refuseBidiInsert(in, one, false); err != nil {
			return err
		}
	}
	if err := refuseBidiUpsert(in, cf); err != nil {
		return err
	}
	if (cf.updates() || cf.ignores()) && in.bidi {
		return errBidiUpdate(in)
	}
	return checkUpsertSet(in, cf)
}

// checkUpsertWrites refuses an upsert whose update branch writes an
// Immutable column, by Update, or in's Version column, by Update or Set.
func checkUpsertWrites(in *EntityInfo, cf *ConflictClause) error {
	if in.immutable {
		for _, c := range cf.Update {
			if col := &in.Columns[c]; col.Immutable {
				return fmt.Errorf("velox: %s: %s: %w", in.Name, col.Field, ErrImmutable)
			}
		}
	}
	if v, ok := in.VersionColumn(); ok && cf.writes(v) {
		return fmt.Errorf("velox: %s: %s: %w", in.Name, in.Columns[v].Field, ErrVersionSet)
	}
	return nil
}

// checkUpsertSet checks cf's update branch: checkUpsertWrites' checks hold,
// and each of its assignments (Set) is Set, Add, Sub or an expression of a
// column of in that Update does not copy and no other assignment writes;
// ValidateSetters' checks hold, an
// Add or an expression refuses an encoded column, and an expression names
// only in's columns and holds no aggregate or window function. The
// conflict target's condition holds no relation or subquery.
func checkUpsertSet(in *EntityInfo, cf *ConflictClause) error {
	if err := checkUpsertWrites(in, cf); err != nil {
		return err
	}
	for i, a := range cf.Set {
		if err := checkCol(in, a.Column); err != nil {
			return err
		}
		field := in.Columns[a.Column].Field
		switch a.Op {
		case AssignSet:
		case AssignAdd, AssignSub:
			if in.Columns[a.Column].Codec {
				return errCodecAdd(in, a.Column)
			}
		case AssignExpr:
			if err := checkUpsertExpr(in, a); err != nil {
				return err
			}
		default:
			return fmt.Errorf("velox: %s: an upsert's setter of %s is not Set, SetNull, Add, Sub or SetExpr", in.Name, field)
		}
		if slices.Contains(cf.Update, a.Column) || slices.ContainsFunc(cf.Set[:i], func(b Assignment) bool { return b.Column == a.Column }) {
			return fmt.Errorf("velox: %s: the upsert's update branch assigns %s twice", in.Name, field)
		}
	}
	if err := ValidateSetters(in, cf.Set); err != nil {
		return err
	}
	for _, p := range cf.TargetWhere {
		if p.n.Op == opZero {
			return fmt.Errorf("velox: %s: OnConflictWhere holds the zero Predicate", in.Name)
		}
		if hasSubquery(p.n) {
			return fmt.Errorf("velox: %s: OnConflictWhere is a partial index's predicate, which holds no relation or subquery", in.Name)
		}
	}
	for _, p := range cf.Where {
		if p.n.Op == opZero {
			return fmt.Errorf("velox: %s: UpdateWhere holds the zero Predicate", in.Name)
		}
	}
	if len(cf.Where) > 0 && keepsRow(cf) {
		return fmt.Errorf("velox: %s: UpdateWhere conditions the update branch, and the upsert has none: follow OnConflict with Update, UpdateAll or UpdateSet", in.Name)
	}
	return nil
}

// checkUpsertExpr checks the expression a assigns in an upsert's update
// branch, as checkSetExpr checks an UPDATE's.
func checkUpsertExpr(in *EntityInfo, a Assignment) error {
	t, ok := a.Value.(Term)
	if !ok {
		return fmt.Errorf("velox: %s: an expression assignment to %s that holds a %T, not a term", in.Name, in.Columns[a.Column].Field, a.Value)
	}
	if err := checkTermCols(t, func(c int) error { return checkCol(in, c) }); err != nil {
		return err
	}
	switch {
	case t.kind != termExpr:
		return fmt.Errorf("velox: %s: an assignment to %s is not an expression", in.Name, in.Columns[a.Column].Field)
	case hasAgg(t):
		return fmt.Errorf("velox: %s: the expression assigned to %s holds an aggregate, which an upsert cannot compute", in.Name, in.Columns[a.Column].Field)
	case hasWindow(t):
		return fmt.Errorf("velox: %s: the expression assigned to %s holds a window function, which an upsert cannot compute", in.Name, in.Columns[a.Column].Field)
	case hasRel(t):
		return fmt.Errorf("velox: %s: the expression assigned to %s holds a relation's aggregate; read it with a query, then set the value", in.Name, in.Columns[a.Column].Field)
	case in.Columns[a.Column].Codec:
		return errCodecSetExpr(in, a.Column)
	}
	return nil
}

// resolveUpdateAll is cf, a new clause when nil, with UpdateAll's columns
// in Update and DoNothing cleared: every column of in but the primary
// key's, the conflict columns, the Immutable columns and the Version
// column, in the entity's order, and those Set assigns. With none left, the branch is Ignore's,
// which keeps the existing row.
func resolveUpdateAll(in *EntityInfo, cf *ConflictClause) *ConflictClause {
	var out ConflictClause
	if cf != nil {
		out = *cf
	}
	v, hasVersion := in.VersionColumn()
	out.DoNothing, out.Update = false, nil
	for i := range in.Columns {
		switch {
		case slices.Contains(in.PrimaryKey, i), slices.Contains(out.Columns, i), in.Columns[i].Immutable, hasVersion && i == v,
			slices.ContainsFunc(out.Set, func(a Assignment) bool { return a.Column == i }):
			continue
		}
		out.Update = append(out.Update, i)
	}
	if len(out.Update) == 0 && len(out.Set) == 0 {
		out.Ignore = true
	}
	return &out
}

// FillDefault sets the field that ptr points to as column c's Default or
// DefaultFunc says. A DefaultFunc returns the element type of a pointer field
// (velox-gen's Nillable), which is stored through a new pointer. It is not
// generic, so that the reflect.Value it uses is not compiled into every
// package that inserts.
func FillDefault(c *ColumnInfo, ptr any) {
	v := reflect.ValueOf(ptr).Elem()
	switch {
	case c.HasDefault && v.IsZero():
		if c.copyDefault {
			v.Set(defaultValue(c.Default))
		} else {
			v.Set(reflect.ValueOf(c.Default))
		}
	case c.DefaultFunc != nil && v.IsZero():
		d := reflect.ValueOf(c.DefaultFunc())
		if t := v.Type(); t.Kind() == reflect.Pointer && d.Type() != t {
			p := reflect.New(t.Elem())
			p.Elem().Set(d)
			d = p
		}
		v.Set(d)
	}
}

// defaultValue is a column's static default as a reflect.Value: a deep copy,
// so that entities never share a pointee, a slice's array or a map.
func defaultValue(d any) reflect.Value {
	return cloneValue(reflect.ValueOf(d))
}

// holdsRefs reports whether a value of type t shares memory with its copy:
// whether cloneValue has anything to copy in it.
func holdsRefs(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface:
		return true
	case reflect.Array:
		return t.Len() > 0 && holdsRefs(t.Elem())
	case reflect.Struct:
		for f := range t.Fields() {
			if f.IsExported() && holdsRefs(f.Type) {
				return true
			}
		}
	}
	return false
}

// cloneValue returns a deep copy of v, through pointers, slices, maps, arrays,
// interfaces and exported struct fields; v must not be cyclic. A nil pointer,
// slice, map or interface stays nil. A struct's unexported fields are copied
// with the struct, shallowly; anything else is copied as is.
func cloneValue(v reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Interface:
		if v.IsNil() {
			return v
		}
		r := reflect.New(v.Type()).Elem()
		r.Set(cloneValue(v.Elem()))
		return r
	case reflect.Pointer:
		if v.IsNil() {
			return v
		}
		p := reflect.New(v.Type().Elem())
		p.Elem().Set(cloneValue(v.Elem()))
		return p
	case reflect.Slice:
		if v.IsNil() {
			return v
		}
		s := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		if v.Type().Elem().Kind() == reflect.Uint8 {
			reflect.Copy(s, v)
			return s
		}
		for i := range v.Len() {
			s.Index(i).Set(cloneValue(v.Index(i)))
		}
		return s
	case reflect.Map:
		if v.IsNil() {
			return v
		}
		m := reflect.MakeMapWithSize(v.Type(), v.Len())
		for it := v.MapRange(); it.Next(); {
			m.SetMapIndex(it.Key(), cloneValue(it.Value()))
		}
		return m
	case reflect.Array:
		a := reflect.New(v.Type()).Elem()
		for i := range v.Len() {
			a.Index(i).Set(cloneValue(v.Index(i)))
		}
		return a
	case reflect.Struct:
		s := reflect.New(v.Type()).Elem()
		s.Set(v)
		for i := range v.NumField() {
			if f := s.Field(i); f.CanSet() { // exported
				f.Set(cloneValue(v.Field(i)))
			}
		}
		return s
	}
	return v
}

// ZeroInt reports whether ptr points to an integer holding zero.
func ZeroInt(ptr any) bool {
	v := reflect.ValueOf(ptr).Elem()
	return (v.CanInt() || v.CanUint()) && v.IsZero()
}

// InsertColumns lists the columns an INSERT writes: every column but skip.
func InsertColumns(in *EntityInfo, skip int) []int {
	cols := make([]int, 0, len(in.Columns))
	for i := range in.Columns {
		if i != skip {
			cols = append(cols, i)
		}
	}
	return cols
}

// InsertAllowed asks the policy's Insert about the row of in at p, prepared
// and validated, unless WithoutPolicy.
func InsertAllowed(ctx context.Context, db *DB, in *EntityInfo, p unsafe.Pointer) error {
	db = db.In(ctx)
	if pol := in.policy; pol != nil && pol.Insert != nil && db.bypass == "" {
		if err := pol.Insert(ctx, db, p); err != nil {
			if m, ok := errors.AsType[*rowMisuseError](err); ok {
				return newStageError(in.Name, "policy", m.err)
			}
			return &PolicyError{Entity: in.Name, Op: OpInsert, Err: err}
		}
	}
	return nil
}

// errHiddenRow is why an upsert that affected fewer rows than it sent is
// denied: the policy's condition kept a conflicting row from being updated.
var errHiddenRow = errors.New("the existing row is hidden from this upsert")

// ErrUnknownAffected is why an upsert conditioned on the policy is denied
// when the driver did not report its count (-1).
var ErrUnknownAffected = errors.New("the driver did not report the rows the upsert affected, so a hidden row cannot be told apart")

// CheckUpserted denies an upsert whose update branch the scope conditioned on
// the policy, when it affected fewer rows than it sent: a conflicting row the
// policy hides was neither inserted nor updated. Without the count (-1) a
// hidden row cannot be told apart, so it fails closed.
func CheckUpserted(st *Statement, affected int64) error {
	switch {
	case !st.upsertPolicy:
		return nil
	case affected < 0:
		return &PolicyError{Entity: st.Entity.Name, Op: OpUpdate, Err: ErrUnknownAffected}
	case affected < int64(st.upsertRows):
		return &PolicyError{Entity: st.Entity.Name, Op: OpUpdate, Err: errHiddenRow}
	}
	return nil
}

// ErrNothingToInsert is the error of an insert into in when its only column is
// the generated key.
func ErrNothingToInsert(in *EntityInfo) error {
	return fmt.Errorf("velox: %s: nothing to insert: the only column is the generated key", in.Name)
}

// FillInsertDefaults fills the defaults of an insert's rows, FillDefaults
// of each: the row at one, or else the n rows of size bytes from many. An
// InsertBulk's (set is BulkSetters) are left to Insert, which fills them
// once every row's query has passed its checks. It is not generic, so that
// an entity's insert does not compile the loop.
func FillInsertDefaults(in *EntityInfo, set Setters, one, many unsafe.Pointer, size uintptr, n int) {
	switch {
	case IsBulk(set):
	case one != nil:
		FillDefaults(in, one)
	default:
		for i := range n {
			FillDefaults(in, unsafe.Add(many, uintptr(i)*size))
		}
	}
}

// FillDefaults fills the Default or DefaultFunc of each column of in that
// has one into the row at p, where the field holds its zero value, as
// FillDefault does. It is not generic, so that an entity's insert does not
// compile a loop of its own.
func FillDefaults(in *EntityInfo, p unsafe.Pointer) {
	for i := range in.Columns {
		if c := &in.Columns[i]; c.HasDefault || c.DefaultFunc != nil {
			FillDefault(c, fieldAddr(in, p, i))
		}
	}
}

// fieldAddr is a pointer to the field of column col of the row of in at p,
// as Meta's addr returns it.
func fieldAddr(in *EntityInfo, p unsafe.Pointer, col int) any {
	c := &in.Columns[col]
	return reflect.NewAt(GoType(*c), unsafe.Add(p, c.off)).Interface()
}

// setKey stores id in the integer field ptr points to, column gen of in. It
// is not generic for the reason given on FillDefault.
func setKey(in *EntityInfo, gen int, ptr any, id int64) error {
	v := reflect.ValueOf(ptr).Elem()
	if v.CanInt() {
		if v.OverflowInt(id) {
			return fmt.Errorf("velox: %s: LastInsertId %d overflows the key field %s", in.Name, id, in.Columns[gen].Field)
		}
		v.SetInt(id)
		return nil
	}
	if id < 0 || v.OverflowUint(uint64(id)) {
		return fmt.Errorf("velox: %s: LastInsertId %d overflows the key field %s", in.Name, id, in.Columns[gen].Field)
	}
	v.SetUint(uint64(id))
	return nil
}

// PerStatement is the most rows of n columns of entity in that one statement
// holds on dialect d: half as many on the join entity of a bidirectional
// edge, which also writes each row's mirror (MirrorRows).
func PerStatement(db *DB, in *EntityInfo, n int) int {
	if in.bidi {
		n *= 2
	}
	return max(1, db.maxParams()/n)
}

// perStatementOf is PerStatement for a batch of n rows of cols, counting the
// parameters its statements send: a nullable column that holds NULL in every
// row is the literal NULL (insertNulls) and no parameter, so more rows fit. A
// statement of part of the batch has at least as many such columns, so it
// stays under the limit. addr(i, col) is the pointer to column col's field in
// row i. A batch that fits one statement is not looked into.
func perStatementOf(db *DB, in *EntityInfo, cols []int, n int, addr func(i, col int) any) int {
	per := PerStatement(db, in, len(cols))
	if n <= per {
		return per
	}
	lit := 0
	for _, col := range cols {
		if c := &in.Columns[col]; !c.Nullable || c.Codec {
			continue
		}
		all := true
		for i := range n {
			if !nilField(addr(i, col)) {
				all = false
				break
			}
		}
		if all {
			lit++
		}
	}
	return PerStatement(db, in, max(1, len(cols)-lit))
}

// nilField reports whether ptr, a pointer to a field, points to a nil pointer
// or a nil []byte: what nullCell takes for NULL in a field's value.
func nilField(ptr any) bool {
	v := reflect.ValueOf(ptr).Elem()
	switch v.Kind() {
	case reflect.Pointer:
		return v.IsNil()
	case reflect.Slice:
		return v.IsNil() && v.Type() == reflect.TypeFor[[]byte]()
	}
	return false
}

// MirrorRows gives each row of st, an insert on the join entity of a
// bidirectional edge, its mirror after it: (b, a) for (a, b), unless a and b
// are equal, as a self-link is one row. ent's addM2MEdges writes the mirror
// the same way, as integrity maintenance: the entity's hooks and
// Policy.Insert, which see the caller's rows, never judge it. A row holds the
// two columns in order, as InsertColumns lists them for an entity whose key
// is not generated. It is not generic, and the generic callers only call it,
// so that the entities that are no join entity compile none of it.
func MirrorRows(st *Statement) {
	rows := make([][]any, 0, 2*len(st.Rows))
	for _, r := range st.Rows {
		rows = append(rows, r)
		if !selfLink(r[0], r[1]) {
			rows = append(rows, []any{r[1], r[0]})
		}
	}
	st.Rows = rows
}

// selfLink reports whether the key values a and b, of one Go type, are equal:
// bytes.Equal for a byte slice of any named type, == otherwise. checkBidi and
// checkEdgeBidi refuse, through linkKey, every other key type that == could
// panic on: an interface, and a struct or an array that holds one.
func selfLink(a, b any) bool {
	if x, ok := a.([]byte); ok {
		y, _ := b.([]byte)
		return bytes.Equal(x, y)
	}
	if v := reflect.ValueOf(a); v.Kind() == reflect.Slice {
		return bytes.Equal(v.Bytes(), reflect.ValueOf(b).Bytes())
	}
	return a == b
}

// errBidiUpdate is the error of an update, a Save or an upsert that updates,
// on the join entity of a bidirectional edge: it would change one row of a
// link.
func errBidiUpdate(in *EntityInfo) error {
	return fmt.Errorf("velox: %s: the join entity of a bidirectional edge cannot be updated; delete the link and insert it again", in.Name)
}

// InsertRow sends st, the insert of the row at p that oneStatement made with
// its generated key column gen, and sets out.Affected. A row that sets the
// key of a bidirectional one-to-one edge (EdgeBidi) is inserted with the
// statement that links its partner (bidiInsert). It is not generic, so that
// it is compiled once; the transaction's closure works on copies, made only
// for such a row, so that no other insert allocates for it. It asks the
// Insert policy on the DB the insert runs on: inside the transaction it
// begins, if it begins one.
func InsertRow(ctx context.Context, db *DB, p unsafe.Pointer, st *Statement, gen int, out *Result) error {
	db = db.In(ctx)
	if db.rec != nil {
		return recordInsertRow(ctx, db, p, st, gen, out)
	}
	if in := st.Entity; len(infoBidiKeys(in)) > 0 {
		if keys, vs := bidiRow(in, p); len(keys) > 0 {
			cp := *st
			cp.bidi = &bidiStep{Keys: keys, Vals: vs, Insert: true}
			var res Result
			err := bidiInsert(ctx, db, in, p, keys, vs, gen >= 0, cp.Conflict != nil, func(ctx context.Context, tx *DB) ([]ChangeRow, error) {
				if err := InsertAllowed(ctx, tx, in, p); err != nil {
					return nil, err
				}
				return nil, sendOne(ctx, tx, p, &cp, gen, &res)
			})
			if err == nil {
				out.Affected = res.Affected
			}
			return err
		}
	}
	if db.D == MySQL && st.Conflict != nil && !keepsRow(st.Conflict) && (len(st.fill) > 0 || gen >= 0) && !db.InTx {
		// The upsert and the read of its key and of what it left to the
		// database (readUpserted) see one row, in one transaction.
		cp := *st
		var res Result
		err := db.Tx(ctx, func(ctx context.Context, tx *DB) error {
			if err := InsertAllowed(ctx, tx, st.Entity, p); err != nil {
				return err
			}
			cp.InTx = true
			return sendOne(ctx, tx, p, &cp, gen, &res)
		})
		if err == nil {
			out.Affected = res.Affected
		}
		return err
	}
	if err := InsertAllowed(ctx, db, st.Entity, p); err != nil {
		return err
	}
	return sendOne(ctx, db, p, st, gen, out)
}

// sendOne sends st, the insert of the row at p with its generated key column
// gen, planned by PlanInsert, on db, reads back into the row what the
// database assigned (the key, and the columns its defaults filled), and sets
// out.Affected.
func sendOne(ctx context.Context, db *DB, p unsafe.Pointer, st *Statement, gen int, out *Result) error {
	in := st.Entity
	if len(st.ret) > 0 && db.D != MySQL {
		back, err := sendReturning(ctx, db, st, p, nil)
		if err != nil {
			return err
		}
		out.Affected = back
		if len(st.Returning) == 0 && !st.upsertPolicy {
			// Without RETURNING (a hook dropped it), no row tells nothing; a
			// policy-conditioned upsert was rendered with it, as prepare
			// checks, so no row back is a hidden row.
			return nil
		}
		return CheckUpserted(st, back)
	}
	res, err := ExecWrite(ctx, db, st)
	if err != nil {
		return err
	}
	out.Affected = res.Affected
	if db.D == MySQL && st.Conflict != nil {
		if err := CheckUpserted(st, res.Affected); err != nil {
			return err
		}
		if res.Affected == 0 || keepsRow(st.Conflict) {
			// A DoNothing upsert reads nothing back: under clientFoundRows
			// its count is 1 whether it inserted the row or kept the
			// existing one, and the read by the conflict values would give
			// the entity the kept row's key and values, which PostgreSQL's
			// RETURNING, returning no row then, never does.
			return nil
		}
		return readUpserted(ctx, db, st, p, gen)
	}
	if gen < 0 {
		if err := CheckUpserted(st, res.Affected); err != nil {
			return err
		}
	} else {
		// st.Conflict, not cf: a rewrite hook may have added or removed the
		// clause. Without a conflict clause a successful insert wrote its
		// row, whether the driver reported the count or not (-1).
		if st.Conflict != nil || !res.HasLastID || res.Affected == 0 {
			return nil
		}
		if err := setKey(in, gen, fieldAddr(in, p, gen), res.LastID); err != nil {
			return err
		}
	}
	if db.D != MySQL || res.Affected == 0 || len(st.fill) == 0 {
		return nil
	}
	return readFilled(ctx, db, st, []unsafe.Pointer{p})
}

// ConditionedUpsert predicts, before the scope runs, whether the update
// branch of an InsertAll of n rows of entity in may get a condition: its
// interceptors', a WithFilter filter's, its policy's Read or Write, or a
// Rewrite hook's. A row those conditions hide fails the upsert once the
// statement has written the others, and a returned row that matches no
// entity fails it too (placeUpserted), so such an InsertAll of several rows
// runs in a transaction, which the failure rolls back. The scope conditions an
// upsert that updates, on any dialect but MySQL (which refuses it), of an
// entity with a Read or Write policy, unless WithoutPolicy; a DB with a
// Rewrite hook may condition any, which matters when the rows read values
// back (reads: a generated key, or a column with a declared default), and
// so may UpdateWhere's condition.
func ConditionedUpsert(ctx context.Context, db *DB, in *EntityInfo, cf *ConflictClause, n int, reads bool) bool {
	return n > 1 && cf != nil && !keepsRow(cf) && db.D != MySQL &&
		(reads && len(cf.Where) > 0 || len(in.filters) > 0 || len(db.Cfg.Filters) > 0 || reads && len(db.Cfg.Rewrites) > 0 ||
			InfoPolicy(in) != nil && (InfoPolicy(in).Read != nil || InfoPolicy(in).Write != nil) && db.bypass == "")
}

// keepsRow reports whether cf keeps a conflicting row as it is with no
// update branch: DoNothing, or an empty Update without Ignore, which MySQL
// renders as a no-op assignment. Ignore's branch is an update branch.
func keepsRow(cf *ConflictClause) bool { return cf.DoNothing || !cf.updates() && !cf.ignores() }
