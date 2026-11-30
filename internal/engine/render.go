package engine

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// writer renders a statement. With argsOnly it collects the arguments and
// writes no text: the text is cached (render_cache.go), and one code path for
// both keeps the arguments in the order of the placeholders.
type writer struct {
	d        Dialect
	in       *EntityInfo
	b        strings.Builder
	args     []any
	argsOnly bool
	alias    string // the alias of the subquery being written, and its nesting
	depth    int
	// qualify names the table before each column of a condition outside any
	// subquery: an upsert's condition is on the existing row, and on
	// PostgreSQL a bare column there may also be EXCLUDED's.
	qualify bool
	// raw is set while a raw condition (ExprRawNode) is written: its
	// columns are always qualified (colRef).
	raw bool
	// grouped is set while a grouped projection's ORDER BY is written.
	grouped bool
	// upsert is set while an upsert's update branch is written: an
	// ExcludedTerm may name the inserted row there, and nowhere else.
	upsert bool
	// joins are the statement's joins; joinAlias is the alias of the one whose
	// target's conditions are being written, "" outside it.
	joins     []JoinClause
	joinAlias string
	// path is the JSON path of the OpJSON whose kid is being written: its
	// column is then the value at the path. nil outside one.
	path *JSONPath
	// filter is set while a condition is written whose value only keeps
	// or drops a row (filterPred): there SQL NULL and false are alike.
	// neg is set under an odd number of NOTs within it. Where filter is
	// set and neg is not, PostgreSQL writes a typed JSON path condition
	// as containment (jsonContain), which is false where the typed form
	// is NULL.
	filter, neg bool
	// err is the first error writing found: a JSON value that does not
	// encode, or a condition comparing a JSON column. The text and
	// arguments are then not used.
	err error
	// track says the writer records in shown, for each argument, what a log
	// may show of it (ShownArgs); next is the next argument's, which argOf,
	// plainArg and colArg set and arg resets to ArgHidden.
	track bool
	shown []ArgShow
	next  ArgShow
	// spans are the terms of a PostgreSQL projection written so far, with
	// their arguments, for a repeat to share (repeat.go). reuse, when not
	// 0, is the placeholder the next argument writes in place of binding
	// one: the repeat of a span is being written.
	spans []termSpan
	reuse int
	// keys is the grouped projection being written on MySQL, whose result
	// and ordering terms that repeat a GROUP BY key are written as
	// ANY_VALUE of it (anyKey); nil elsewhere.
	keys *Projection
	// having is set while a projection's HAVING is written, outside any
	// aggregate in it: a term there that repeats a GROUP BY key is written
	// with its placeholders, on PostgreSQL, or as MIN of it, on MySQL
	// (havingTerm).
	having bool
	// distinct is the DISTINCT projection being written on MySQL, whose
	// orderings by a result term are written as ANY_VALUE of it
	// (distinctRepeat); nil elsewhere.
	distinct *Projection
}

func (w *writer) fail(err error) {
	if w.err == nil {
		w.err = err
	}
}

func (w *writer) str(s string) {
	if !w.argsOnly {
		w.b.WriteString(s)
	}
}

func (w *writer) ident(s string) {
	if !w.argsOnly {
		quote(w.d, &w.b, s)
	}
}

func (w *writer) col(i int32) { w.ident(w.in.Columns[i].Name) }

// predCol writes a condition's column, qualified when w.qualify says so.
func (w *writer) predCol(i int32) {
	if w.path != nil {
		w.jsonValue(i, *w.path)
		return
	}
	w.colRef(i)
}

// colRef writes column i of a condition, qualified as the condition's place
// needs.
func (w *writer) colRef(i int32) {
	switch {
	case w.joinAlias != "" && w.depth == 0:
		w.ident(w.joinAlias)
		w.str(".")
	case w.qualify && w.depth == 0:
		w.table()
		w.str(".")
	case w.raw:
		// A raw condition's text may hold a subquery, whose own tables a
		// bare name would bind to: name the row's table by the alias of
		// the subquery being written, or by the table itself.
		if w.alias != "" {
			w.ident(w.alias)
		} else {
			w.table()
		}
		w.str(".")
	}
	w.col(i)
}

func (w *writer) arg(v any) {
	if w.reuse > 0 {
		if !w.argsOnly {
			placeholder(w.d, &w.b, w.reuse)
		}
		w.reuse++
		w.next = ArgHidden
		return
	}
	w.args = append(w.args, v)
	if w.track {
		w.shown = append(w.shown, w.next)
		w.next = ArgHidden
	}
	if !w.argsOnly {
		placeholder(w.d, &w.b, len(w.args))
	}
}

// colArg binds v, a value of column col: as it is, or when the column is an
// encoded one, as the bytes its codec returns, which on SQLite and MySQL are
// bound as a string when they are valid UTF-8 (textArg). A nil []byte in a
// nullable column binds an untyped nil, NULL whatever the driver makes of a
// nil []byte. Every value written to a column goes through it, so that only
// the arguments hold the bytes (hooks see v).
func (w *writer) colArg(col int, v any) {
	if bs, ok := v.([]byte); ok && bs == nil && w.in.Columns[col].Nullable {
		v = nil
	}
	if w.in.Columns[col].Codec {
		b, err := encodeCol(w.in, col, v)
		if err != nil {
			w.fail(err)
		}
		v = b
		if bs, ok := b.([]byte); ok && textArg(w.d, bs) {
			v = string(bs)
		}
	}
	if w.track {
		w.next = showOf(&w.in.Columns[col])
	}
	w.arg(v)
}

// argOf binds v, a value compared with column col of the current entity.
func (w *writer) argOf(col int32, v any) {
	if w.track {
		w.next = showOf(&w.in.Columns[col])
	}
	w.arg(v)
}

// plainArg binds v, a value velox computed, such as a limit.
func (w *writer) plainArg(v any) {
	if w.track {
		w.next = ArgShown
	}
	w.arg(v)
}

// textArg reports whether the encoded value bs is bound as a string on
// dialect d. SQLite stores a []byte as a BLOB whatever the column's affinity,
// and its JSON functions read a BLOB as JSONB; a string is stored as TEXT.
// MySQL's driver, with interpolateParams=true, writes a []byte as a binary
// string, which a JSON column refuses (error 3144); a string it writes as
// text. Bytes that are not valid UTF-8, which only a binary codec returns,
// stay []byte (a BLOB on SQLite) rather than becoming a string that is not
// text. PostgreSQL's drivers take a []byte for jsonb and json as the
// document.
func textArg(d Dialect, bs []byte) bool {
	return (d == SQLite || d == MySQL) && utf8.Valid(bs)
}

var cmpText = [...]string{OpEQ: " = ", OpNEQ: " <> ", OpGT: " > ", OpGTE: " >= ", OpLT: " < ", OpLTE: " <= "}

// RenderStmt returns a statement's SQL and arguments, or why it cannot be
// sent: a JSON value that does not encode, a condition comparing a JSON
// column, or a column index the entity does not have, from a handle made by
// hand (NumberCol{I: 42}). The render cache calls it on a miss only, and a
// shape that fails is not cached, so the check costs a hit nothing.
func RenderStmt(d Dialect, st *Statement) (string, []any, error) {
	if err := checkColumns(st, "a column handle names"); err != nil {
		return "", nil, err
	}
	w := writer{d: d, in: st.Entity}
	w.statement(st)
	if w.err != nil {
		return "", nil, w.err
	}
	return w.b.String(), w.args, nil
}

// statement writes a statement of any kind.
func (w *writer) statement(st *Statement) {
	switch st.Op {
	case OpSelect:
		w.selectStmt(st)
	case OpInsert:
		w.insertStmt(st)
	case OpUpdate:
		w.updateStmt(st)
	case OpDelete:
		w.deleteStmt(st)
	default:
		panic(fmt.Sprintf("velox: render: unknown statement kind %d", st.Op))
	}
}

// table writes the entity's table, qualified by its schema when it has one.
func (w *writer) table() {
	if w.in.Schema != "" {
		w.ident(w.in.Schema)
		w.str(".")
	}
	w.ident(w.in.Table)
}

func (w *writer) where(ps []Predicate) {
	for i, p := range ps {
		if i == 0 {
			w.str(" WHERE ")
		} else {
			w.str(" AND ")
		}
		w.filterPred(p.n)
	}
}

// filterPred writes the condition n where its value only keeps or drops a
// row: a WHERE, a join's ON, a HAVING, or a subquery's conditions. No NOT
// is around it there, whatever is around the subquery.
func (w *writer) filterPred(n Node) {
	filter, neg := w.filter, w.neg
	w.filter, w.neg = true, false
	w.pred(n)
	w.filter, w.neg = filter, neg
}

func (w *writer) columns(cs []int) {
	for i, c := range cs {
		if i > 0 {
			w.str(", ")
		}
		w.col(int32(c))
	}
}

// returning writes the RETURNING clause of a write that reads columns back,
// but on MySQL, which has none. A statement with returnOld (PostgreSQL 18)
// names each column before the write, old."c", and, but for a delete, after
// it, new."c".
func (w *writer) returning(st *Statement) {
	if len(st.Returning) == 0 || w.d == MySQL {
		return
	}
	w.str(" RETURNING ")
	if !st.returnOld {
		w.columns(st.Returning)
		return
	}
	w.prefixed("old.", st.Returning)
	if st.Op != OpDelete {
		w.str(", ")
		w.prefixed("new.", st.Returning)
	}
}

// prefixed writes the columns cs, each after prefix: old."c", new."c".
func (w *writer) prefixed(prefix string, cs []int) {
	for i, c := range cs {
		if i > 0 {
			w.str(", ")
		}
		w.str(prefix)
		w.col(int32(c))
	}
}
