package engine

import (
	"fmt"
	"math/bits"
	"reflect"
	"strconv"
	"time"
)

// inLen is the number of values an IN list of n values is written with:
// the next power of two up to 1024, and the next multiple of 1024 up to
// 16384, the last value repeated, so that lists of many lengths share a few
// shapes in the render cache. A repeated value changes neither IN nor NOT
// IN. A longer list, such as a load's chunk under the dialect's parameter
// limit, is written as it is. On PostgreSQL a list of integers or strings
// is an array instead (arrayIn).
func inLen(n int) int {
	switch {
	case n <= 1 || n > 16384:
		return n
	case n <= 1024:
		return 1 << bits.Len(uint(n-1))
	default:
		return (n + 1023) &^ 1023
	}
}

// inFit is the longest IN list that inLen writes with at most n values; 1
// when n is below 1.
func inFit(n int) int {
	switch {
	case n <= 1:
		return 1
	case n > 16384:
		return n
	case n < 1024:
		return 1 << (bits.Len(uint(n)) - 1)
	default:
		return n &^ 1023
	}
}

// isNilArg reports a value that SQL compares with IS NULL, not =. It
// recognizes an untyped nil and a nil []byte only: a nil value of another type
// (a nil *int64 in an any, say) is compared with =, which matches nothing.
func isNilArg(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case []byte:
		return x == nil
	}
	return false
}

// cmpArg binds v, the value a condition compares column col, or the
// JSON path w.path in it, with. On PostgreSQL a value compared with a
// JSONKindTextTime path is bound as text and cast to timestamptz, as the
// held text is: the cast rounds both to the microsecond alike, where pgx
// would cut a bound time.Time instead. A time.Time is first moved within
// textTimeMin and textTimeMax (textTimeBound), on every dialect; on
// PostgreSQL it is then written as its text, to the nanosecond. The SQL
// depends on the condition alone, never on the value, as the render cache
// keys the condition.
func (w *writer) cmpArg(col int32, v any) {
	if w.path == nil || w.path.Kind != JSONKindTextTime {
		w.argOf(col, v)
		return
	}
	if t, ok := v.(time.Time); ok {
		t = textTimeBound(t)
		v = t
		if w.d == Postgres {
			v = t.Format(time.RFC3339Nano)
		}
	}
	if w.d != Postgres {
		w.argOf(col, v)
		return
	}
	w.str("CAST(CAST(")
	w.argOf(col, v)
	w.str(" AS text) AS timestamptz)")
}

// Bounds of the times a JSONKindTextTime condition binds. The path holds
// a year from 1000 to 9999 only, with an offset of at most 14:59, so a time
// moved to these compares with every value it holds as it did. Past them
// the dialects fail: PostgreSQL's text of a time spells no year before 1,
// MySQL's driver binds a year from 1 to 9999 only, and SQLite's text of a
// year past 9999 sorts before the others. The first is not the zero
// time.Time, which MySQL's driver writes as 0000-00-00 when it interpolates;
// the last has no fraction, which MySQL would round into the year 10000.
var (
	textTimeMin = time.Date(1, 1, 2, 0, 0, 0, 0, time.UTC)
	textTimeMax = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
)

// textTimeBound is t in UTC, moved within textTimeMin and textTimeMax.
func textTimeBound(t time.Time) time.Time {
	t = t.UTC()
	switch {
	case t.Before(textTimeMin):
		return textTimeMin
	case t.After(textTimeMax):
		return textTimeMax
	}
	return t
}

func (w *writer) pred(n Node) {
	if n.Op == OpJSON {
		w.json(n)
		return
	}
	if n.Op >= OpEQ && n.Op <= OpLikeFold && w.in.Columns[n.Col].Codec && w.path == nil {
		// Every condition that holds a value; IsNull and NotNull hold none.
		w.fail(errCodecCondition(w.in, int(n.Col)))
	}
	if w.constCmp(n) {
		return
	}
	switch n.Op {
	case OpEQ, OpNEQ, OpGT, OpGTE, OpLT, OpLTE:
		w.predCol(n.Col)
		w.str(cmpText[n.Op])
		w.cmpArg(n.Col, n.V)
	case OpIn, OpNotIn:
		vs := n.V.([]any)
		if len(vs) == 0 {
			if n.Op == OpIn {
				w.str("1 = 0")
			} else {
				w.str("1 = 1")
			}
			return
		}
		w.predCol(n.Col)
		if w.arrayIn(vs) {
			w.arrayArg(n.Op == OpNotIn, vs, &w.in.Columns[n.Col])
			return
		}
		if n.Op == OpNotIn {
			w.str(" NOT IN (")
		} else {
			w.str(" IN (")
		}
		for i := range inLen(len(vs)) {
			if i > 0 {
				w.str(", ")
			}
			w.argOf(n.Col, vs[min(i, len(vs)-1)])
		}
		w.str(")")
	case OpBetween:
		w.predCol(n.Col)
		w.str(" BETWEEN ")
		w.cmpArg(n.Col, n.V)
		w.str(" AND ")
		w.cmpArg(n.Col, n.W)
	case OpLike:
		w.predCol(n.Col)
		w.str(" LIKE ")
		w.argOf(n.Col, n.V)
		// ! escapes on every dialect: a backslash would read differently
		// under MySQL's NO_BACKSLASH_ESCAPES and PostgreSQL's
		// standard_conforming_strings, and ! means the same under both.
		w.str(" ESCAPE '!'")
	case OpFold:
		w.str("LOWER(")
		w.predCol(n.Col)
		w.str(") = LOWER(")
		w.argOf(n.Col, n.V)
		w.str(")")
	case OpLikeFold:
		w.str("LOWER(")
		w.predCol(n.Col)
		w.str(") LIKE LOWER(")
		w.argOf(n.Col, n.V)
		w.str(") ESCAPE '!'")
	case OpIsNull:
		w.predCol(n.Col)
		w.str(" IS NULL")
	case OpNotNull:
		w.predCol(n.Col)
		w.str(" IS NOT NULL")
	case OpAllow:
		// Only an Allow written into a Where or a Not reaches here: a
		// policy's Allow is dropped before rendering.
		w.str("1 = 1")
	case OpAnd, OpOr:
		if len(n.Kids) == 0 {
			if n.Op == OpAnd {
				w.str("1 = 1")
			} else {
				w.str("1 = 0")
			}
			return
		}
		w.str("(")
		for i, k := range n.Kids {
			if i > 0 {
				if n.Op == OpAnd {
					w.str(" AND ")
				} else {
					w.str(" OR ")
				}
			}
			w.pred(k)
		}
		w.str(")")
	case OpNot:
		w.str("NOT (")
		w.neg = !w.neg
		w.pred(n.Kids[0])
		w.neg = !w.neg
		w.str(")")
	case OpExists:
		w.exists(n)
	case OpThrough:
		w.through(n)
	case OpJoined:
		w.joined(n)
	case OpExpr:
		w.expr(n)
	case OpJSONHas:
		w.jsonHas(n)
	case OpJSONEmpty:
		w.jsonEmpty(n)
	case OpJSONContains:
		w.jsonContains(n)
	case opJSONLike:
		w.jsonLike(n)
	case opRowIn:
		w.rowIn(n)
	default:
		w.fail(fmt.Errorf("velox: %s: a condition of unknown kind %d", w.in.Name, n.Op))
	}
}

// constCmp writes n and reports true when it is an = or <> whose value is
// written as text: a nil, as IS NULL or IS NOT NULL, or a bool (boolCmp).
func (w *writer) constCmp(n Node) bool {
	if (n.Op == OpEQ || n.Op == OpNEQ) && isNilArg(n.V) {
		w.predCol(n.Col)
		if n.Op == OpEQ {
			w.str(" IS NULL")
		} else {
			w.str(" IS NOT NULL")
		}
		return true
	}
	if b, ok := w.boolConst(n); ok {
		w.boolCmp(n, b)
		return true
	}
	return false
}

// boolConst reports whether n compares a bool column, outside a JSON path,
// with = or <> to a constant bool, and gives the constant. Such a
// comparison is written without an argument (boolCmp), so its value is
// shape, which nodeKey keys.
func (w *writer) boolConst(n Node) (bool, bool) {
	if (n.Op != OpEQ && n.Op != OpNEQ) || w.path != nil {
		return false, false
	}
	b, ok := n.V.(bool)
	if !ok || w.in.Columns[n.Col].fast&^fastPtr != fastBool {
		return false, false
	}
	return b, true
}

// boolCmp writes the comparison of n's bool column with the constant b. On
// PostgreSQL it is the column alone or NOT the column, as ent writes it: a
// bound bool leads PostgreSQL's generic plan, which pgx's statement cache
// reaches after five runs, to misjudge the selectivity. col = true is col
// and col = false is NOT col in SQL's three-valued logic, NULL included. NOT
// binds tighter than AND and OR, and every And, Or and Not is parenthesised.
// MySQL and SQLite store a bool as an integer, and SQLite's planner uses an
// index for a comparison and not for a bare column: there the constant is
// the literal 1 or 0, the value their drivers bind for true and false.
func (w *writer) boolCmp(n Node, b bool) {
	if w.d == Postgres {
		if b == (n.Op == OpNEQ) {
			w.str("NOT ")
		}
		w.predCol(n.Col)
		return
	}
	w.predCol(n.Col)
	w.str(cmpText[n.Op])
	if b {
		w.str("1")
	} else {
		w.str("0")
	}
}

// rowIn writes the opRowIn node n: (a, b) IN ((?, ?), …).
func (w *writer) rowIn(n Node) {
	cols, rows := n.V.([]int), n.W.([][]any)
	w.str("(")
	for i, c := range cols {
		if i > 0 {
			w.str(", ")
		}
		w.predCol(int32(c))
	}
	w.str(") IN (")
	for r := range inLen(len(rows)) {
		if r > 0 {
			w.str(", ")
		}
		w.str("(")
		for i, v := range rows[min(r, len(rows)-1)] {
			if i > 0 {
				w.str(", ")
			}
			w.argOf(int32(cols[i]), v)
		}
		w.str(")")
	}
	w.str(")")
}

// through writes Of on a many-to-many relation: an EXISTS on the join entity,
// correlated with the current table's column n.col, holding the conditions on
// the join's rows.
func (w *writer) through(n Node) {
	join := n.V.(*EntityInfo)
	in, outer, depth := w.in, w.alias, w.depth
	w.subquery(join, n.W.(int), in, int(n.Col), castNone)
	for _, k := range n.Kids {
		w.str(" AND ")
		w.filterPred(k)
	}
	w.str(")")
	w.in, w.alias, w.depth = in, outer, depth
}

// exists writes EXISTS over a relation. The subquery's table is aliased
// vx<depth>, so it is told apart from the outer table even when they are the
// same table; the correlation names the outer side by its alias, or by its
// table at the top; the target's conditions are unqualified and bind to the
// innermost table. A many-to-many relation is an EXISTS on the join entity
// holding one on the target, which holds the conditions; the inner EXISTS is
// written even with none: it asserts that the target row exists, and the
// scope adds the target's Read conditions to it.
func (w *writer) exists(n Node) {
	l := n.V.(Link)
	if l.Recursive {
		w.walkExists(n, l)
		return
	}
	owner, outer, depth := w.in, w.alias, w.depth
	if l.Join != nil {
		w.subquery(l.Join, l.JoinOwner, owner, l.OwnerCol, castNone)
		w.joinOn(l.JoinOn)
		w.str(" AND ")
		w.subquery(l.Target, l.TargetCol, l.Join, l.JoinTarget, castNone)
	} else {
		w.subquery(l.Target, l.TargetCol, owner, l.OwnerCol, linkCast(l))
	}
	for _, k := range n.Kids {
		w.str(" AND ")
		w.filterPred(k)
	}
	if l.Join != nil {
		w.str(")")
	}
	w.str(")")
	w.in, w.alias, w.depth = owner, outer, depth
}

// joinOn writes on, the Read conditions of a Via's middle entity, each
// after AND, on the table the EXISTS or join being written reads.
func (w *writer) joinOn(on []Node) {
	for _, k := range on {
		w.str(" AND ")
		w.filterPred(k)
	}
}

// linkCast is the cast of l's correlation: castOwner for Link.TextKey,
// castTarget for Link.TextTarget, castNone otherwise.
func linkCast(l Link) int {
	switch {
	case l.TextKey:
		return castOwner
	case l.TextTarget:
		return castTarget
	}
	return castNone
}

// subquery opens an EXISTS on in, aliased one level deeper, correlated by
// in.Columns[col] = from.Columns[fromCol], where from is the table of w.alias,
// or the statement's table when there is no alias yet. With castOwner, the
// outer column is an integer made text, to meet a text key (Link.TextKey):
// the cast is on the outer side, so an index on the key still serves. On
// MySQL it is CONCAT(x), not CAST(x AS CHAR): a CAST's text has the
// connection's collation as firmly as the column has its own, and MySQL
// refuses to compare the two when they differ (error 1267), while CONCAT's
// yields to the column's.
//
// With castTarget, a text column meets an integer key (Link.TextTarget).
// The key stays bare, so its index serves each outer row, and the column
// is the integer it spells (intOf), or NULL when it spells none (ADR
// 0161). An unsigned 64-bit key, whose values pass int64's, is the
// exception: the key is made text, as castOwner makes the column. It
// leaves w writing conditions on in.
func (w *writer) subquery(in *EntityInfo, col int, from *EntityInfo, fromCol int, cast int) {
	w.depth++
	alias := "vx" + strconv.Itoa(w.depth)
	w.str("EXISTS (SELECT 1 FROM ")
	w.in = in
	w.table()
	w.str(" AS ")
	w.ident(alias)
	w.str(" WHERE ")
	textKey := cast == castTarget && !int64Key(in.Columns[col])
	w.castOpen(textKey)
	w.ident(alias)
	w.str(".")
	w.col(int32(col))
	w.castClose(textKey)
	w.str(" = ")
	w.in = from
	if cast == castTarget && !textKey {
		w.intOf(w.alias, fromCol)
	} else {
		w.outerCol(w.alias, fromCol, cast == castOwner)
	}
	w.in = in
	w.alias = alias
}

// int64Key reports whether every value of the integer column c is an
// int64: a signed integer, or an unsigned one of 32 bits or fewer.
func int64Key(c ColumnInfo) bool {
	switch base(c.Type).Kind() {
	case reflect.Uint, reflect.Uint64, reflect.Uintptr:
		return false
	}
	return true
}

// int64Text is a regular expression that a text matches exactly when it is
// an int64 written as strconv.FormatInt writes it: "0", or an optional "-"
// and digits with no leading zero, from -9223372036854775808 to
// 9223372036854775807. It holds no "?", which MySQL's driver would count
// as a parameter, and no backslash, which MySQL's NO_BACKSLASH_ESCAPES
// reads differently. TestInt64Text checks it against strconv.
const int64Text = `^(0|-{0,1}[1-9][0-9]{0,17}|-{0,1}[1-8][0-9]{18}|-{0,1}9(` +
	`[01][0-9]{17}|2[01][0-9]{16}|22[0-2][0-9]{15}|223[0-2][0-9]{14}|` +
	`2233[0-6][0-9]{13}|22337[01][0-9]{12}|2233720[0-2][0-9]{10}|` +
	`22337203[0-5][0-9]{9}|223372036[0-7][0-9]{8}|2233720368[0-4][0-9]{7}|` +
	`22337203685[0-3][0-9]{6}|223372036854[0-6][0-9]{5}|` +
	`2233720368547[0-6][0-9]{4}|22337203685477[0-4][0-9]{3}|` +
	`223372036854775[0-7][0-9]{2}|22337203685477580[0-7])|` +
	`-9223372036854775808)$`

// intOf writes column col of w.in, a text column around a subquery, as the
// int64 it spells, or NULL when it spells none, so that "7" meets the key
// 7 and "07", " 7", "+7", "7.0", "" or a number past int64 meet nothing,
// as when the key is compared as text. The guard comes first, in a CASE,
// so no other text reaches the cast, which would fail on PostgreSQL, and
// on MySQL in a write's Where under strict mode:
//
//   - PostgreSQL: CASE WHEN c COLLATE "C" ~ 'int64Text' THEN CAST(c AS
//     BIGINT) END. "C" because a nondeterministic collation refuses a
//     regular expression. An int2 or int4 key meets the bigint through
//     PostgreSQL's integer operator family, which its index serves.
//   - MySQL: CASE WHEN c REGEXP 'int64Text' AND c NOT REGEXP '[^-0-9]'
//     THEN CAST(c AS SIGNED) END. The second test refuses a final line
//     break, before which ICU's "$" can also match.
//   - SQLite: CASE WHEN CAST(CAST(c AS INTEGER) AS TEXT) = c THEN CAST(c
//     AS INTEGER) END. SQLite has no regular expressions, and its cast
//     never fails: it reads a text's leading integer, 0 when there is
//     none, clamped to int64's range, so only an int64's own text comes
//     back unchanged. The text compare is the column's, as the key's text
//     was.
func (w *writer) intOf(outer string, col int) {
	c := func() { w.outerCol(outer, col, false) }
	w.str("CASE WHEN ")
	switch w.d {
	case Postgres:
		c()
		w.str(` COLLATE "C" ~ '` + int64Text + `' THEN CAST(`)
		c()
		w.str(" AS BIGINT)")
	case MySQL:
		c()
		w.str(" REGEXP '" + int64Text + "' AND ")
		c()
		w.str(" NOT REGEXP '[^-0-9]' THEN CAST(")
		c()
		w.str(" AS SIGNED)")
	default:
		w.str("CAST(CAST(")
		c()
		w.str(" AS INTEGER) AS TEXT) = ")
		c()
		w.str(" THEN CAST(")
		c()
		w.str(" AS INTEGER)")
	}
	w.str(" END")
}

// outerCol writes column col of w.in, the table around a subquery, named by
// outer, its alias, or by its table when there is no alias yet. With text,
// it is an integer made text, as subquery says.
func (w *writer) outerCol(outer string, col int, text bool) {
	w.castOpen(text)
	if outer != "" {
		w.ident(outer)
	} else {
		w.table()
	}
	w.str(".")
	w.col(int32(col))
	w.castClose(text)
}

// castOpen opens, when on, the cast of an integer to text that castClose
// closes: CAST(x AS TEXT), or CONCAT(x) on MySQL, as subquery says.
func (w *writer) castOpen(on bool) {
	switch {
	case !on:
	case w.d == MySQL:
		w.str("CONCAT(")
	default:
		w.str("CAST(")
	}
}

// castClose closes castOpen's cast.
func (w *writer) castClose(on bool) {
	switch {
	case !on:
	case w.d == MySQL:
		w.str(")")
	default:
		w.str(" AS TEXT)")
	}
}
