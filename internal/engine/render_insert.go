package engine

import (
	"fmt"
	"reflect"
)

// nullCell reports whether v, the value of column col, binds as NULL: a nil
// pointer, a nil interface or, as colArg binds it, a nil []byte, in a nullable
// column without a codec. A codec encodes nil, as JSON null say, so such a
// column never holds the SQL NULL here.
func nullCell(in *EntityInfo, col int, v any) bool {
	c := &in.Columns[col]
	if !c.Nullable || c.Codec {
		return false
	}
	switch v := v.(type) {
	case nil:
		return true
	case []byte:
		return v == nil
	}
	rv := reflect.ValueOf(v)
	return rv.Kind() == reflect.Pointer && rv.IsNil()
}

// insertNulls says, for each entry of st.Columns, whether every row of the
// INSERT holds NULL there; nil when no column does. Such a column is written
// as the literal NULL and not as a parameter per row: the column is still
// written, so a DEFAULT of the column does not apply, as before, and the
// statement carries fewer arguments. buf is where the result lives when it
// fits, so that most statements do not allocate for it.
func insertNulls(st *Statement, buf []bool) []bool {
	if len(st.Rows) == 0 {
		return nil
	}
	var mask []bool
	for i, col := range st.Columns {
		if c := &st.Entity.Columns[col]; !c.Nullable || c.Codec {
			continue
		}
		all := true
		for _, row := range st.Rows {
			if i >= len(row) || !nullCell(st.Entity, col, row[i]) {
				all = false
				break
			}
		}
		if !all {
			continue
		}
		if mask == nil {
			if len(st.Columns) <= len(buf) {
				mask = buf[:len(st.Columns)]
			} else {
				mask = make([]bool, len(st.Columns))
			}
		}
		mask[i] = true
	}
	return mask
}

func (w *writer) insertStmt(st *Statement) {
	w.str("INSERT INTO ")
	w.table()
	if len(st.Columns) == 0 {
		w.defaultValues(st)
	} else {
		w.str(" (")
		w.columns(st.Columns)
		w.str(") VALUES ")
		w.insertRows(st)
	}
	if st.Conflict != nil {
		w.conflict(st.Conflict)
	}
	w.returning(st)
}

// defaultValues writes the rows of an insert that lists no column, each
// stored with every column's default (ADR 0093): DEFAULT VALUES, one row,
// on PostgreSQL and SQLite; () VALUES (), (), … on MySQL.
func (w *writer) defaultValues(st *Statement) {
	if w.d == MySQL {
		w.str(" () VALUES ")
		for r := range st.Rows {
			if r > 0 {
				w.str(", ")
			}
			w.str("()")
		}
		return
	}
	if len(st.Rows) > 1 {
		w.fail(fmt.Errorf("velox: %s: an INSERT of %d rows lists no column, which only MySQL can send", w.in.Name, len(st.Rows)))
	}
	w.str(" DEFAULT VALUES")
}

// insertRows writes the VALUES rows of an insert: a column NULL in every row
// as the literal NULL (insertNulls), a cell left to the column's default as
// DEFAULT (defaultCell), and every other cell as a parameter.
func (w *writer) insertRows(st *Statement) {
	var buf [64]bool
	nulls := insertNulls(st, buf[:])
	for r, row := range st.Rows {
		if r > 0 {
			w.str(", ")
		}
		w.str("(")
		for i, v := range row {
			if i > 0 {
				w.str(", ")
			}
			if nulls != nil && nulls[i] {
				w.str("NULL")
				continue
			}
			if st.dflt && defaultCell(w.d, st, st.Columns[i], v) {
				w.str("DEFAULT")
				continue
			}
			w.colArg(st.Columns[i], v)
		}
		w.str(")")
	}
}

// conflict writes the upsert clause. On PostgreSQL and SQLite the update
// branch's condition names the existing row's columns by its table. MySQL
// has neither a conflict target nor DO NOTHING: ON DUPLICATE KEY UPDATE
// applies to any unique key, keeping the existing row is a no-op assignment,
// and the inserted values come from the row alias new (MySQL 8.4 and
// later). The alias makes an unqualified column name on the right side
// ambiguous (error 1052), so the no-op assignment, an Add and an
// expression's columns qualify it with the table. MySQL cannot take the
// update branch's condition, the target's or a named constraint; SQLite
// cannot take a named constraint. Each fails the statement.
func (w *writer) conflict(cf *ConflictClause) {
	noop := cf.ignores()
	keep := keepsRow(cf)
	if w.d == MySQL {
		switch {
		case len(cf.Where) > 0:
			w.fail(fmt.Errorf("velox: %s: MySQL's ON DUPLICATE KEY UPDATE takes no condition, so it cannot take UpdateWhere", w.in.Name))
		case len(cf.TargetWhere) > 0:
			w.fail(fmt.Errorf("velox: %s: MySQL's ON DUPLICATE KEY UPDATE names no conflict target, so it cannot take OnConflictWhere", w.in.Name))
		case cf.Constraint != "":
			w.fail(fmt.Errorf("velox: %s: MySQL's ON DUPLICATE KEY UPDATE names no constraint, so it cannot take OnConstraint", w.in.Name))
		}
		w.str(" AS new ON DUPLICATE KEY UPDATE ")
		if keep || noop {
			w.col(int32(cf.Columns[0]))
			w.str(" = ")
			w.table()
			w.str(".")
			w.col(int32(cf.Columns[0]))
			return
		}
		w.upsertSet(cf)
		return
	}
	switch {
	case cf.Constraint != "" && w.d != Postgres:
		w.fail(fmt.Errorf("velox: %s: OnConstraint is PostgreSQL's; name the conflict by its columns", w.in.Name))
	case cf.Constraint != "":
		w.str(" ON CONFLICT ON CONSTRAINT ")
		w.ident(cf.Constraint)
	default:
		w.str(" ON CONFLICT (")
		w.columns(cf.Columns)
		w.str(")")
		// The conflict target's WHERE names a partial unique index, which
		// PostgreSQL infers by the form of its predicate: written as it
		// is, never as containment.
		filter := w.filter
		w.filter = false
		for i, p := range cf.TargetWhere {
			if i == 0 {
				w.str(" WHERE ")
			} else {
				w.str(" AND ")
			}
			w.pred(p.n)
		}
		w.filter = filter
	}
	if keep {
		w.str(" DO NOTHING")
		return
	}
	w.str(" DO UPDATE SET ")
	if noop {
		w.col(int32(cf.Columns[0]))
		w.str(" = ")
		w.table()
		w.str(".")
		w.col(int32(cf.Columns[0]))
	} else {
		w.upsertSet(cf)
	}
	w.qualify, w.upsert = true, true
	w.where(cf.Where)
	w.qualify, w.upsert = false, false
}

// upsertSet writes the assignments of an upsert's update branch: Update's
// copies of the inserted row's values, then Set's, then the Version bump.
// An Add or Sub adds to the existing row's value, named by its table, as an
// UPDATE's does; an expression's columns are the existing row's, by its
// table, and an ExcludedTerm the inserted row's.
func (w *writer) upsertSet(cf *ConflictClause) {
	for i, c := range cf.Update {
		if i > 0 {
			w.str(", ")
		}
		w.col(int32(c))
		w.str(" = ")
		w.excluded(int32(c))
	}
	w.qualify, w.upsert = true, true
	for i, a := range cf.Set {
		if i > 0 || len(cf.Update) > 0 {
			w.str(", ")
		}
		w.col(int32(a.Column))
		w.str(" = ")
		switch a.Op {
		case AssignSet:
			w.colArg(a.Column, a.Value)
		case AssignAdd:
			w.arith(a, " + ")
		case AssignSub:
			w.arith(a, " - ")
		case AssignExpr:
			w.setExpr(a)
		default:
			w.fail(fmt.Errorf("velox: %s: an upsert's assignment to %s is not Set, Add, Sub or an expression", w.in.Name, w.in.Columns[a.Column].Field))
		}
	}
	w.qualify, w.upsert = false, false
	w.bumpVersion()
}

// excluded writes column c of the row an upsert proposes: EXCLUDED's on
// PostgreSQL and SQLite, the row alias new's on MySQL.
func (w *writer) excluded(c int32) {
	if w.d == MySQL {
		w.str("new.")
	} else {
		w.str("EXCLUDED.")
	}
	w.col(c)
}

// bumpVersion adds 1 to the existing row's Version column in an upsert's
// update branch, naming it by its table: on MySQL a bare name is ambiguous
// beside the alias new, and on PostgreSQL it may be EXCLUDED's.
func (w *writer) bumpVersion() {
	v, ok := w.in.VersionColumn()
	if !ok {
		return
	}
	w.str(", ")
	w.col(int32(v))
	w.str(" = ")
	w.table()
	w.str(".")
	w.col(int32(v))
	w.str(" + 1")
}
