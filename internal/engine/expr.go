package engine

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

// ExprSlot is what fills one ? of an expression's text: a column of the
// statement's entity (Col, when not negative), a term (Term, when not nil, and
// Col is then ignored), or, for Col -1 and no Term, the next of the values.
type ExprSlot struct {
	Col  int32
	Term *Term
}

// exprData is the V of an OpExpr and the text of an expression Term: the
// text split at each ?, and what fills each ? in order.
type exprData struct {
	parts []string   // len(slots)+1 pieces of text
	slots []ExprSlot // what fills each ?
	args  []any      // the values of the slots that are neither, in order
	shape string     // what shapes it in the render cache's key: see seal
	// window says the text holds the word OVER: a window function, which
	// only a result column or an ordering may hold (hasWindow).
	window bool
	// rel says a slot's term is or holds a relation's aggregate (RelTerm),
	// which the scope gives its target's row condition.
	rel bool
	// reason is a raw condition's (ExprRawNode): why its text may read
	// what no policy guards. "" for every other expression.
	reason string
}

// seal sets d's shape from its text pieces and what each slot holds. The
// terms among the slots are sealed already.
func (d *exprData) seal() *exprData {
	b := make([]byte, 1, 32)
	if d.reason != "" {
		b[0] = 1 // a raw condition qualifies its columns (colRef)
	}
	b = binary.AppendUvarint(b, uint64(len(d.slots)))
	for i, p := range d.parts {
		b = binary.AppendUvarint(b, uint64(len(p)))
		b = append(b, p...)
		if i == len(d.slots) {
			break
		}
		switch s := d.slots[i]; {
		case s.Term != nil:
			b = append(b, 2)
			b = append(b, s.Term.shape...)
		case s.Col >= 0:
			b = append(b, 1)
			b = binary.AppendUvarint(b, uint64(s.Col))
		default:
			b = append(b, 0)
		}
	}
	d.shape = string(b)
	return d
}

// exprBanned are the words whose presence in an Expr's text would let it
// read a table the entity's policies do not guard: a subquery starts with
// one of them. FROM is not among them, since EXTRACT, TRIM and SUBSTRING
// use it, and it cannot start a subquery.
//
// The functions after them read a table, a file or a server's state, write
// a sequence, run SQL from a string, or stall the connection, without a
// subquery: PostgreSQL's query_to_xml family, ts_rewrite and ts_stat,
// MySQL's LOAD_FILE and SLEEP, SQLite's load_extension.
//
// The list is a best-effort guard against a developer's mistake, not a
// sandbox: the text is the program's, never a user's, and a function the
// database's owner defined can still read what it likes.
var exprBanned = map[string]bool{
	"SELECT": true, "WITH": true, "TABLE": true, "VALUES": true,
	"UNION": true, "INTERSECT": true, "EXCEPT": true,
	"INTO": true, "RETURNING": true, "PRAGMA": true, "ATTACH": true,
	// PostgreSQL
	"CURSOR_TO_XML": true, "CURSOR_TO_XMLSCHEMA": true,
	"NEXTVAL": true, "SETVAL": true, "CURRVAL": true, "LASTVAL": true,
	"SET_CONFIG": true, "CURRENT_SETTING": true,
	"TS_REWRITE": true, "TS_STAT": true,
	// MySQL
	"LOAD_FILE": true, "SLEEP": true, "BENCHMARK": true,
	"GET_LOCK": true, "RELEASE_LOCK": true, "RELEASE_ALL_LOCKS": true,
	// SQLite
	"LOAD_EXTENSION": true, "READFILE": true, "WRITEFILE": true, "EDIT": true,
}

// exprBannedPrefix are the starts of the names exprBanned refuses as a
// family: PostgreSQL's catalog and admin functions (pg_), large objects
// (lo_), dblink, and the X_to_xml functions that read a query, a table, a
// schema or a database.
var exprBannedPrefix = []string{"PG_", "LO_", "DBLINK", "QUERY_TO_", "TABLE_TO_", "SCHEMA_TO_", "DATABASE_TO_"}

// exprWordBanned reports whether the word w may not appear in an Expr.
func exprWordBanned(w string) bool {
	u := strings.ToUpper(w)
	if exprBanned[u] {
		return true
	}
	for _, p := range exprBannedPrefix {
		if strings.HasPrefix(u, p) {
			return true
		}
	}
	return false
}

// ExprNode makes the condition text, in which each ? is filled by the next
// of slots: a column index of the statement's entity, a term, or the next
// of args, which is bound. It returns an OpInvalid node, never an error, as
// the other typed conditions do, so the statement that holds it fails.
//
// The text is written as given, in parentheses, and must be what a
// condition needs and no more (checkExprText): a string literal of plain
// characters, but no other quote, semicolon, comment, backslash or $, no
// unbalanced parenthesis, and no word that starts a subquery or names a
// function that reads past the row (exprWordBanned). A condition on another
// table is HasWith or InSelect, whose target's policies apply.
//
// A condition holds no window function, in its text or a term's: SQL
// computes windows after WHERE and HAVING, and refuses one there.
func ExprNode(text string, slots []ExprSlot, args []any) Node {
	d, err := newExpr(text, slots, args)
	if err == nil && exprHasWindow(d) {
		err = fmt.Errorf("velox: Expr %q holds a window function (OVER): SQL computes windows after WHERE and HAVING; select it with Calc, or filter on it in an outer query with Raw", text)
	}
	if err != nil {
		return Node{Op: OpInvalid, V: err}
	}
	// Deep: the scope walks it, as an EXISTS, and Group marks what holds it.
	return Node{Op: OpExpr, V: d, Deep: d.rel}
}

// ExprRawNode makes the raw condition text, written as ExprNode's is,
// except that the text may read other tables: a subquery, EXISTS, any
// function. Nothing is added inside it, so no policy, filter or interceptor
// applies there. Its columns are written qualified, by the alias of the
// relation subquery being written, or by the table (colRef), so a subquery
// in the text can name the outer row. The text keeps ExprNode's guard on
// its structure: no semicolon, comment, backslash, $ or #, no unbalanced
// parenthesis, a literal as ExprNode's, and a quoted identifier ("x" or
// `x`) closed with no quote, ?, backslash or control character inside.
// reason, which must say something, is what Statement.RawReasons reports.
func ExprRawNode(reason, text string, slots []ExprSlot, args []any) Node {
	if NoReason(reason) {
		return Node{Op: OpInvalid, V: fmt.Errorf("velox: ExprRaw %q needs a reason, as no policy applies inside its text", text)}
	}
	d, err := newExprText(text, slots, args, true)
	if err != nil {
		return Node{Op: OpInvalid, V: err}
	}
	d.reason = reason
	d.seal()
	return Node{Op: OpExpr, V: d, Deep: d.rel}
}

// exprHasWindow reports whether d's text, or a term among its slots, holds
// a window function.
func exprHasWindow(d *exprData) bool {
	if d.window {
		return true
	}
	for _, s := range d.slots {
		if s.Term != nil && hasWindow(*s.Term) {
			return true
		}
	}
	return false
}

// newExpr checks text and makes the expression of it and its slots.
func newExpr(text string, slots []ExprSlot, args []any) (*exprData, error) {
	return newExprText(text, slots, args, false)
}

// newExprText is newExpr, of a raw condition's text when raw.
func newExprText(text string, slots []ExprSlot, args []any, raw bool) (*exprData, error) {
	window, err := checkExprText(text, raw)
	if err != nil {
		return nil, err
	}
	if raw {
		window = false // a window in a subquery is the subquery's
	}
	if n := strings.Count(text, "?"); n != len(slots) {
		if n > len(slots) {
			return nil, fmt.Errorf("velox: Expr %q has %d ?, and %d arguments: every ? is an argument's place, "+
				"so PostgreSQL's jsonb ?, ?| and ?& cannot be written; use the JSON column's HasKey, "+
				"or jsonb_exists, jsonb_exists_any or jsonb_exists_all", text, n, len(slots))
		}
		return nil, fmt.Errorf("velox: Expr %q has %d ?, and %d arguments", text, n, len(slots))
	}
	values := 0
	for _, s := range slots {
		if s.Term == nil && s.Col < 0 {
			values++
		}
	}
	if values != len(args) {
		return nil, fmt.Errorf("velox: Expr %q has %d places for values, and %d values", text, values, len(args))
	}
	d := &exprData{parts: strings.Split(text, "?"), slots: slots, args: args, window: window}
	for _, s := range slots {
		d.rel = d.rel || s.Term != nil && hasRel(*s.Term)
	}
	return d.seal(), nil
}

// checkExprText refuses text that could name another table, end the
// condition or hide what it holds. It reads the text once. A string literal
// is 'x' with x holding no quote, backslash, ? or control character, so its
// end is the same in every dialect (MySQL and PostgreSQL differ on a
// backslash and on a doubled quote), and what is inside it is data: not
// scanned for words, comments or parentheses. Outside a literal the text may
// hold no other quote, semicolon, backslash, $ or #, no comment, no
// unbalanced parenthesis, no @ before a name (a MySQL variable) and no word
// exprWordBanned refuses.
//
// window reports whether the text holds the word OVER outside a literal: a
// window function, such as COUNT(*) OVER () or ROW_NUMBER() OVER
// (PARTITION BY ? ORDER BY ?). What its parentheses hold is checked as the
// rest of the text is, so a subquery or a refused function inside OVER is
// refused too.
//
// With raw, the text is a raw condition's (ExprRawNode): words are not
// checked, and a quoted identifier is allowed (exprQuoted).
func checkExprText(text string, raw bool) (window bool, err error) {
	name := "Expr"
	if raw {
		name = "ExprRaw"
	}
	bad := func(what string) error {
		if raw {
			return fmt.Errorf("velox: ExprRaw %q: %s: write a value as an argument", text, what)
		}
		return fmt.Errorf("velox: Expr %q: %s: write a value as an argument, and a condition on another table as HasWith or InSelect", text, what)
	}
	if strings.TrimSpace(text) == "" {
		return false, errors.New("velox: " + name + ": the text is empty")
	}
	depth := 0
	for i := 0; i < len(text); {
		c := text[i]
		switch {
		case c == '\'':
			end, why := exprLiteral(text, i)
			if why != "" {
				return false, bad("a string literal " + why + " (it is 'x' with no quote, backslash, ? or control character inside; pass anything else as an argument)")
			}
			i = end
		case raw && (c == '"' || c == '`'):
			end, why := exprQuoted(text, i)
			if why != "" {
				return false, bad("a quoted identifier " + why)
			}
			i = end
		case isIdentStart(c):
			j := i
			for j < len(text) && (isIdentStart(text[j]) || text[j] >= '0' && text[j] <= '9') {
				j++
			}
			if !raw && exprWordBanned(text[i:j]) {
				return false, bad(fmt.Sprintf("the word %s is not allowed", text[i:j]))
			}
			window = window || strings.EqualFold(text[i:j], "OVER")
			i = j
		default:
			if err := exprChar(text, i, &depth, bad); err != nil {
				return false, err
			}
			i++
		}
	}
	if depth != 0 {
		return false, bad("a parenthesis is never closed")
	}
	return window, nil
}

// exprChar checks the byte of text at i, outside a literal and not a word's:
// a character that is never allowed, the start of a comment, or a
// parenthesis, which it counts in depth.
func exprChar(text string, i int, depth *int, bad func(string) error) error {
	c := text[i]
	switch {
	case c < ' ' && c != '\t' && c != '\n' && c != '\r':
		return bad("a control character")
	case strings.IndexByte("\"`;\\$#", c) >= 0:
		return bad(fmt.Sprintf("%q is not allowed", c))
	case c == '@' && exprVariable(text[i+1:]):
		return bad("'@' before a name (a MySQL variable) is not allowed")
	case strings.HasPrefix(text[i:], "--"), strings.HasPrefix(text[i:], "/*"), strings.HasPrefix(text[i:], "*/"):
		return bad(fmt.Sprintf("%q is not allowed", text[i:i+2]))
	case c == '(':
		*depth++
	case c == ')':
		if *depth--; *depth < 0 {
			return bad("a parenthesis closes what it did not open")
		}
	}
	return nil
}

// exprVariable reports whether rest, the text after an @, starts a MySQL
// variable: a name, a quoted name, or @ and a name (a system variable).
// PostgreSQL's operators @@, @> and @ are followed by a space or an
// operand's other start, so they pass.
func exprVariable(rest string) bool {
	rest = strings.TrimPrefix(rest, "@")
	return rest != "" && (isIdentStart(rest[0]) || rest[0] == '\'')
}

// exprLiteral reads the string literal that starts at text[i], a quote, and
// returns the index after its closing quote. why is not empty when it is
// not a literal Expr allows: unterminated, holding a backslash, ? or control
// character, or followed by a quote (a doubled quote).
func exprLiteral(text string, i int) (end int, why string) {
	for j := i + 1; j < len(text); j++ {
		switch c := text[j]; {
		case c == '\'':
			if j+1 < len(text) && text[j+1] == '\'' {
				return 0, "holds a doubled quote"
			}
			return j + 1, ""
		case c == '\\', c == '?', c < ' ':
			return 0, fmt.Sprintf("holds %q", c)
		}
	}
	return 0, "is not closed"
}

// exprQuoted reads the quoted identifier that starts at text[i], a double
// quote or a backtick, and returns the index after its closing one. why is
// not empty when it is not closed, or holds the quote doubled, a ?, a
// backslash or a control character.
func exprQuoted(text string, i int) (end int, why string) {
	q := text[i]
	for j := i + 1; j < len(text); j++ {
		switch c := text[j]; {
		case c == q:
			if j+1 < len(text) && text[j+1] == q {
				return 0, "holds a doubled quote"
			}
			return j + 1, ""
		case c == '\\', c == '?', c < ' ':
			return 0, fmt.Sprintf("holds %q", c)
		}
	}
	return 0, "is not closed"
}

func isIdentStart(b byte) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// expr writes the OpExpr n.
func (w *writer) expr(n Node) { w.exprBody(n.V.(*exprData)) }

// exprBody writes d: its text in parentheses, with its columns written as a
// condition's column is, its terms as terms and its values bound.
//
// A raw condition's columns, its terms' included, are written qualified
// (colRef).
func (w *writer) exprBody(d *exprData) {
	if d.reason != "" && !w.raw {
		w.raw = true
		defer func() { w.raw = false }()
	}
	w.str("(")
	next := 0
	for i, p := range d.parts {
		w.str(p)
		if i == len(d.slots) {
			break
		}
		switch s := d.slots[i]; {
		case s.Term != nil:
			w.term(*s.Term)
		case s.Col >= 0:
			if w.in.Columns[s.Col].Codec {
				w.fail(errCodecExpr(w.in, int(s.Col)))
			}
			w.predCol(s.Col)
		default:
			w.arg(w.exprArg(d.args[next]))
			next++
		}
	}
	w.str(")")
}

// errCodecExpr is the error for an Expr that names the encoded column col
// of in: its stored bytes are not the value, and equality and order of them
// differ by dialect.
func errCodecExpr(in *EntityInfo, col int) error {
	return fmt.Errorf("velox: %s: column %s is an encoded column (JSON in velox-gen), which an Expr cannot name; a JSON handle's Text, Number and HasKey read a value inside it", in.Name, in.Columns[col].Name)
}

// exprKey appends what shapes an expression's text to the render cache's
// key: the text pieces and what each slot holds, sealed with it. The values
// are arguments.
func exprKey(k []byte, d *exprData) []byte { return append(k, d.shape...) }

// checkExprCols calls bad for each column the expression d names, in its
// slots and in the terms among them, and returns the first error.
func checkExprCols(d *exprData, bad func(int) error) error {
	for _, s := range d.slots {
		switch {
		case s.Term != nil:
			if err := checkTermCols(*s.Term, bad); err != nil {
				return err
			}
		case s.Col >= 0:
			if err := bad(int(s.Col)); err != nil {
				return err
			}
		}
	}
	return nil
}

// swapExpr is swapCols of an OpExpr: its columns 0 and 1 trade places.
func swapExpr(n Node) Node {
	n.V = swapExprData(n.V.(*exprData))
	return n
}

// swapExprData is a copy of d with columns 0 and 1 traded, in its terms too.
func swapExprData(d *exprData) *exprData {
	c := *d
	c.slots = make([]ExprSlot, len(d.slots))
	for i, s := range d.slots {
		switch {
		case s.Term != nil:
			t := swapTerm(*s.Term)
			c.slots[i] = ExprSlot{Col: s.Col, Term: &t}
		case s.Col >= 0:
			c.slots[i] = ExprSlot{Col: swapCol(s.Col)}
		default:
			c.slots[i] = s
		}
	}
	return c.seal()
}

// RawReasons returns the reasons of the raw conditions (velox.ExprRaw and
// velox.FieldInSelectRaw) st holds, in the order they are written: in
// Where, a join's On, a per-owner read's join entity conditions
// (EachClause.JoinOn), an upsert's conditions and update branch, the
// assignments, the orderings and a projection's terms, keys and Having,
// at any depth (inside Or, Not, an expression or a relation's condition or
// aggregate). It is nil when st holds none. An Around hook reads it to
// record that a statement read past the policies, and why; a raw condition
// does not set PolicyBypass, as the policies still apply to the
// statement's own rows.
func (st *Statement) RawReasons() []string {
	var rs []string
	preds := func(ps []Predicate) {
		for _, p := range ps {
			rs = nodeRawReasons(rs, p.n)
		}
	}
	terms := func(ts []Term) {
		for _, t := range ts {
			rs = termRawReasons(rs, t)
		}
	}
	sets := func(as []Assignment) {
		for _, a := range as {
			if t, ok := a.Value.(Term); ok && a.Op == AssignExpr {
				rs = termRawReasons(rs, t)
			}
		}
	}
	preds(st.Where)
	for i := range st.Joins {
		preds(st.Joins[i].On)
	}
	if st.Each != nil {
		preds(st.Each.JoinOn)
	}
	sets(st.Set)
	if st.Project != nil {
		terms(st.Project.Terms)
		terms(st.Project.GroupBy)
		preds(st.Project.Having)
	}
	for _, o := range st.OrderBy {
		if t, ok := o.Expr.(Term); ok {
			rs = termRawReasons(rs, t)
		}
	}
	if st.Conflict != nil {
		preds(st.Conflict.TargetWhere)
		preds(st.Conflict.Where)
		sets(st.Conflict.Set)
	}
	return rs
}

// termRawReasons appends to rs the reasons of the raw conditions in t: in
// its expression's slots, its relation's conditions and what it is of.
func termRawReasons(rs []string, t Term) []string {
	if t.x != nil {
		rs = exprRawReasons(rs, t.x)
	}
	if t.r != nil {
		rs = nodeRawReasons(rs, t.r.n)
	}
	if t.of != nil {
		rs = termRawReasons(rs, *t.of)
	}
	return rs
}

// exprRawReasons appends to rs d's reason, if any, and those of the terms
// in its slots.
func exprRawReasons(rs []string, d *exprData) []string {
	if d.reason != "" {
		rs = append(rs, d.reason)
	}
	for _, sl := range d.slots {
		if sl.Term != nil {
			rs = termRawReasons(rs, *sl.Term)
		}
	}
	return rs
}

// nodeRawReasons appends to rs the reasons of the raw conditions in n and
// its kids.
func nodeRawReasons(rs []string, n Node) []string {
	switch n.Op {
	case OpExpr:
		rs = exprRawReasons(rs, n.V.(*exprData))
	case opNamedSub:
		// A FieldInSelectRaw not resolved yet.
		if s := n.V.(*namedSub); s.reason != "" {
			rs = append(rs, s.reason)
		}
	case OpExists:
		// A FieldInSelectRaw once resolved, and the conditions the scope
		// added for an edge.Via.
		if l, ok := n.V.(Link); ok {
			if l.Raw != "" {
				rs = append(rs, l.Raw)
			}
			for _, k := range l.Where {
				rs = nodeRawReasons(rs, k)
			}
			for _, k := range l.JoinOn {
				rs = nodeRawReasons(rs, k)
			}
		}
	}
	for _, k := range n.Kids {
		rs = nodeRawReasons(rs, k)
	}
	return rs
}
