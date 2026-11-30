package engine

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
)

func (w *writer) updateStmt(st *Statement) {
	w.str("UPDATE ")
	w.table()
	w.str(" SET ")
	for i, a := range st.Set {
		if i > 0 {
			w.str(", ")
		}
		w.col(int32(a.Column))
		w.str(" = ")
		switch a.Op {
		case AssignAdd:
			w.arith(a, " + ")
			continue
		case AssignSub:
			w.arith(a, " - ")
			continue
		case AssignExpr:
			w.setExpr(a)
			continue
		case AssignAppend:
			w.jsonAppend(a)
			continue
		case AssignSkip:
			w.fail(fmt.Errorf("velox: %s: a skipped setter of column %d reached the statement", w.in.Name, a.Column))
			continue
		}
		w.colArg(a.Column, a.Value)
	}
	w.where(st.Where)
	w.returning(st)
}

// arith writes the column plus or minus the value. PostgreSQL and MySQL raise on
// an integer that overflows. SQLite makes it a REAL and stores it, and a later Scan
// of the row fails; nor does it know the field's range. So there an integer column
// writes CASE WHEN … THEN abs(-9223372036854775808) ELSE x END, as abs of the least
// integer is SQLite's error of integer overflow. An int64's condition is
// typeof(x) = 'real', as the REAL below the least integer rounds to it and compares
// equal; a narrower field's is x NOT BETWEEN its range. A NULL column stays NULL.
func (w *writer) arith(a Assignment, op string) {
	if w.in.Columns[a.Column].Codec {
		w.fail(errCodecAdd(w.in, a.Column))
	}
	x := func() {
		if w.upsert {
			// The existing row's value, by its table: a bare name is
			// EXCLUDED's on PostgreSQL and ambiguous beside MySQL's new.
			w.table()
			w.str(".")
		}
		w.col(int32(a.Column))
		w.str(op)
		if dec := w.in.Columns[a.Column].decimal; w.d == MySQL && dec[0] != 0 {
			// Bound as text and interpolated, '0.0001', the argument would make
			// the sum a DOUBLE; cast, it stays exact.
			w.str("CAST(")
			w.colArg(a.Column, a.Value)
			w.str(" AS DECIMAL(" + strconv.Itoa(int(dec[0])) + "," + strconv.Itoa(int(dec[1])) + "))")
			return
		}
		w.colArg(a.Column, a.Value)
	}
	lo, hi, ok := intRange(w.in.Columns[a.Column].Type)
	if w.d != SQLite || !ok {
		x()
		return
	}
	if lo == math.MinInt64 {
		w.str("CASE WHEN typeof(")
		x()
		w.str(") = 'real'")
	} else {
		w.str("CASE WHEN ")
		x()
		w.str(" NOT BETWEEN " + strconv.FormatInt(lo, 10) + " AND " + strconv.FormatInt(hi, 10))
	}
	w.str(" THEN abs(-9223372036854775808) ELSE ")
	x()
	w.str(" END")
}

// intRange is what a field of type t, a reflect.Type, can hold that SQLite can: the
// range of an integer kind, or of a pointer to one; ok is false for any other kind.
// A uint or uint64 stops at SQLite's largest integer.
func intRange(t any) (lo, hi int64, ok bool) {
	if rtype(t) == nil {
		return 0, 0, false
	}
	b := base(t)
	switch b.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return -1 << (b.Bits() - 1), 1<<(b.Bits()-1) - 1, true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if b.Bits() == 64 {
			return 0, math.MaxInt64, true
		}
		return 0, 1<<b.Bits() - 1, true
	}
	return 0, 0, false
}

func (w *writer) deleteStmt(st *Statement) {
	w.str("DELETE FROM ")
	w.table()
	w.where(st.Where)
	if st.recorded || st.returnOld {
		// Only a recorded delete reads rows back; any other ignores a
		// Returning a Rewrite hook set, as it always has.
		w.returning(st)
	}
}
