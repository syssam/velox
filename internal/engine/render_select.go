package engine

import (
	"fmt"
	"strconv"
)

func (w *writer) selectStmt(st *Statement) {
	if st.Each != nil {
		w.eachSelect(st)
		return
	}
	if st.Project != nil {
		w.projectStmt(st)
		return
	}
	joined := len(st.Joins) > 0
	w.joins, w.qualify = st.Joins, joined
	w.str("SELECT ")
	if st.GroupBy != 0 {
		w.groupKey(st.GroupBy - 1)
		w.str(", ")
	}
	switch {
	case st.Count:
		w.str("COUNT(*)")
	case st.Exists:
		w.str("1")
	case st.Aggregate != 0:
		if len(st.Columns) != 1 {
			w.fail(fmt.Errorf("velox: %s: an aggregate reads one column, not %d", w.in.Name, len(st.Columns)))
			break
		}
		c := int32(st.Columns[0])
		agg := func() {
			w.str(aggregateSQL[st.Aggregate])
			w.str("(")
			w.col(c)
			w.str(")")
		}
		if decimalAgg(w.d, w.in, st.Aggregate == AggregateSum || st.Aggregate == AggregateAvg, c) {
			w.sqliteDecimalAgg(agg)
		} else {
			agg()
		}
	default:
		if st.Distinct {
			w.str("DISTINCT ")
		}
		w.selectColumns(st.Columns, joined)
		w.joinColumns()
		if st.OrderValues {
			w.orderValueColumns(st.OrderBy)
		}
	}
	w.str(" FROM ")
	w.table()
	w.joinClauses()
	w.where(st.Where)
	if st.GroupBy != 0 {
		w.str(" GROUP BY ")
		w.groupKey(st.GroupBy - 1)
	}
	w.orderBy(st.OrderBy, joined)
	w.qualify = false
	w.selectTail(st)
}

// joinColumns writes the columns of every joined target, each under the join's
// alias, after the statement's own.
func (w *writer) joinColumns() {
	for i := range w.joins {
		t := w.joins[i].Link.Target
		for c := range t.Columns {
			w.str(", ")
			w.ident(joinAlias(i + 1))
			w.str(".")
			w.ident(t.Columns[c].Name)
		}
	}
}

// orderValueColumns writes, after the columns of a SELECT of rows, the
// value of each term of os that is an expression (OrderValueTerm), the n-th
// under the alias velox_order_<n>: Statement.OrderValues. Each copy binds
// its own values, as an expression's IS NULL term in ORDER BY does.
func (w *writer) orderValueColumns(os []OrderTerm) {
	n := 0
	for _, o := range os {
		if !OrderValueTerm(o) {
			continue
		}
		w.str(", ")
		w.term(o.Expr.(Term))
		w.str(" AS ")
		w.ident("velox_order_" + strconv.Itoa(n))
		n++
	}
}

// joinColumnAlias is the name a joined column goes by inside a per-owner
// window, whose derived table could not hold two columns of one name.
func joinColumnAlias(join, col int) string { return joinAlias(join+1) + "_" + strconv.Itoa(col) }

// joinColumnsAs is joinColumns for the inside of a window: each column under
// its own name, which the outer query reads.
func (w *writer) joinColumnsAs() {
	for i := range w.joins {
		t := w.joins[i].Link.Target
		for c := range t.Columns {
			w.str(", ")
			w.ident(joinAlias(i + 1))
			w.str(".")
			w.ident(t.Columns[c].Name)
			w.str(" AS ")
			w.ident(joinColumnAlias(i, c))
		}
	}
}

// joinColumnsOuter reads, in the query around a window, the columns joinColumnsAs named.
func (w *writer) joinColumnsOuter() {
	for i := range w.joins {
		for c := range w.joins[i].Link.Target.Columns {
			w.str(", ")
			w.ident(joinColumnAlias(i, c))
		}
	}
}

// joinClauses writes the joins after the FROM: each target under its alias,
// on the owner's key equal to the target's, and the target's Read conditions.
// A condition of a left join belongs here and not in the WHERE: a row without
// a visible target stays.
func (w *writer) joinClauses() {
	for i := range w.joins {
		j := &w.joins[i]
		alias := joinAlias(i + 1)
		if j.Left {
			w.str(" LEFT JOIN ")
		} else {
			w.str(" JOIN ")
		}
		owner := w.in
		w.in = j.Link.Target
		w.table()
		w.str(" AS ")
		w.ident(alias)
		w.str(" ON ")
		w.ident(alias)
		w.str(".")
		w.col(int32(j.Link.TargetCol))
		w.str(" = ")
		w.in = owner
		w.table()
		w.str(".")
		w.col(int32(j.Link.OwnerCol))
		w.in, w.joinAlias, w.alias = j.Link.Target, alias, alias
		for _, p := range j.On {
			w.str(" AND ")
			w.filterPred(p.n)
		}
		w.in, w.joinAlias, w.alias = owner, "", ""
	}
}

// joined writes the conditions of an OpJoined node, on the target of the join
// the node names. They are written under the join's alias, and are the
// statement's own conditions: on a left join they keep only rows that have
// a target.
func (w *writer) joined(n Node) {
	i, ok := joinOf(w.joins, n.Col)
	if !ok || w.depth != 0 || w.joinAlias != "" {
		w.fail(fmt.Errorf("velox: %s: a condition on a joined relation needs Join or LeftJoin of it in the same query, and cannot be inside Has or another joined condition", w.in.Name))
		return
	}
	in, alias := w.in, w.alias
	w.in, w.joinAlias, w.alias = w.joins[i].Link.Target, joinAlias(i+1), joinAlias(i+1)
	if len(n.Kids) == 0 {
		w.str("1 = 1")
	}
	for k, c := range n.Kids {
		if k > 0 {
			w.str(" AND ")
		}
		w.pred(c)
	}
	w.in, w.joinAlias, w.alias = in, "", alias
}

// groupKey writes a grouped aggregate's key column.
func (w *writer) groupKey(col int) {
	if w.in.Columns[col].Codec {
		w.fail(errCodecGroupBy(w.in, col))
	}
	w.col(int32(col))
}

// selectColumns writes the columns cs of a SELECT, every column when cs is
// nil, each qualified by the table when qualified says so.
func (w *writer) selectColumns(cs []int, qualified bool) {
	n := len(cs)
	if cs == nil {
		n = len(w.in.Columns)
	}
	for i := range n {
		if i > 0 {
			w.str(", ")
		}
		if qualified {
			w.table()
			w.str(".")
		}
		if cs == nil {
			w.col(int32(i))
		} else {
			w.col(int32(cs[i]))
		}
	}
}

// orderBy writes ORDER BY os, when there are any, each column qualified by
// the table when qualified says so.
func (w *writer) orderBy(os []OrderTerm, qualified bool) {
	for i, o := range os {
		if i == 0 {
			w.str(" ORDER BY ")
		} else {
			w.str(", ")
		}
		if o.Expr != nil {
			w.orderTerm(o)
			continue
		}
		if o.Rel != 0 {
			w.joinedOrder(o)
			continue
		}
		if w.in.Columns[o.Column].Codec {
			w.fail(errCodecOrderBy(w.in, o.Column))
		}
		// NULL sorts after every value, ascending, as PostgreSQL sorts it:
		// MySQL and SQLite sort it first, so a term of IS NULL goes before.
		// After's condition counts on it.
		emulate, native := w.nullsWay(o, w.in.Columns[o.Column].Nullable)
		for k := range 2 {
			if k == 0 && !emulate {
				continue
			}
			if qualified {
				w.table()
				w.str(".")
			}
			w.col(int32(o.Column))
			w.orderDir(o, k == 0, native)
		}
	}
}

// nullsFirst reports whether o sorts NULL before every value: as its Nulls
// says, or, by default, when it descends, as PostgreSQL sorts it.
func nullsFirst(o OrderTerm) bool {
	switch o.Nulls {
	case NullsFirst:
		return true
	case NullsLast:
		return false
	}
	return o.Desc
}

// nullsWay returns how w places NULL for o, whose term can be NULL when
// nullable says so. emulate is a term of IS NULL before o's: PostgreSQL
// needs none by default, and MySQL has no NULLS clause. native is NULLS
// FIRST or LAST after it, which PostgreSQL and SQLite write when o's Nulls
// is set. By default SQLite keeps the IS NULL term, so that the SQL of an
// ordering without Nulls does not change.
func (w *writer) nullsWay(o OrderTerm, nullable bool) (emulate, native bool) {
	switch {
	case !nullable:
		return false, false
	case o.Nulls == 0:
		return w.d != Postgres, false
	case w.d == MySQL:
		return true, false
	}
	return false, true
}

// orderDir writes what follows an ordering's term. Of the IS NULL term
// before it, when isNull says so, it is DESC when o sorts NULL first. Else
// it is o's direction, then NULLS FIRST or LAST when native says so.
func (w *writer) orderDir(o OrderTerm, isNull, native bool) {
	if isNull {
		w.str(" IS NULL")
		if nullsFirst(o) {
			w.str(" DESC")
		}
		w.str(", ")
		return
	}
	if o.Desc {
		w.str(" DESC")
	}
	switch {
	case !native:
	case nullsFirst(o):
		w.str(" NULLS FIRST")
	default:
		w.str(" NULLS LAST")
	}
}

// joinedOrder writes an ordering by a column of a joined target.
func (w *writer) joinedOrder(o OrderTerm) {
	i, ok := joinOf(w.joins, o.Rel-1)
	if !ok {
		w.fail(fmt.Errorf("velox: %s: an ordering by a joined relation needs Join or LeftJoin of it in the same query", w.in.Name))
		return
	}
	t := w.joins[i].Link.Target
	if o.Column < 0 || o.Column >= len(t.Columns) {
		w.fail(fmt.Errorf("velox: %s: an ordering names column %d of %s, which has %d", w.in.Name, o.Column, t.Name, len(t.Columns)))
		return
	}
	if t.Columns[o.Column].Codec {
		w.fail(errCodecOrderBy(t, o.Column))
	}
	// NULL sorts after every value here too, as orderBy puts it. The column
	// is NULL when it is nullable, or when a left join found no target.
	emulate, native := w.nullsWay(o, t.Columns[o.Column].Nullable || w.joins[i].Left)
	for k := range 2 {
		if k == 0 && !emulate {
			continue
		}
		w.ident(joinAlias(i + 1))
		w.str(".")
		w.ident(t.Columns[o.Column].Name)
		w.orderDir(o, k == 0, native)
	}
}

// selectTail writes a SELECT's LIMIT, OFFSET and lock. LIMIT is a literal
// in every dialect. SQLite runs a statement whose LIMIT is a parameter about
// eight times slower, preparing it again at each run
// (TestSQLiteLimitLiteral). PostgreSQL's generic plan, which a cached
// statement takes after five runs, cannot see a parameter's row count and
// may pick a slower join (TestPostgresLimitLiteral). An application uses
// few page sizes, so each is a statement of its own. OFFSET stays a
// parameter: its values are unbounded.
func (w *writer) selectTail(st *Statement) {
	if st.Limit > 0 {
		w.str(" LIMIT ")
		w.str(strconv.Itoa(st.Limit))
	}
	if st.Offset > 0 {
		if st.Limit == 0 && w.d != Postgres {
			w.str(" LIMIT ")
			w.str(noLimit(w.d))
		}
		w.str(" OFFSET ")
		w.plainArg(st.Offset)
	}
	if st.Lock != 0 && w.d != SQLite { // SQLite: WithSQLiteLockingReads, which drops the clause
		w.str(lockSQL[st.Lock])
		if st.LockWait != 0 {
			w.str(lockWaitSQL[st.LockWait])
		}
	}
}
