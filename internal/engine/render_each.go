package engine

import "fmt"

// The aliases of a per-owner read: the join entity, the owner's key read
// through it, the row's rank within its owner, and the ranked rows. The rank
// and the owner's key share the outer query's names with the target's
// columns, so a windowed read refuses a target column of either name.
const (
	eachJoin  = "vx_j"
	eachOwner = "vx_owner"
	eachRank  = "vx_rn"
	eachRows  = "vx"
)

// eachSelect writes a SELECT with Each: the rows of each owner apart. With
// a per-owner Limit, a derived table ranks each owner's rows with
// ROW_NUMBER() in the statement's order, and the outer query keeps the first
// Limit of each; every condition, the scope's included, is inside it, so a
// row they leave out takes no rank. A many-to-many read joins the join entity
// and reads the owner's key from it, last; its columns are qualified by the
// target's table, as are the top-level columns of its conditions. With
// Count, it counts each owner's rows instead (eachCount).
func (w *writer) eachSelect(st *Statement) {
	c := st.Each
	if st.Exists || st.Aggregate != 0 {
		w.fail(fmt.Errorf("velox: %s: a per-owner read cannot test for a row or aggregate", w.in.Name))
		return
	}
	if st.Count {
		w.eachCount(st)
		return
	}
	window, join := c.windowed(w.in), c.Join != nil
	// A joined relation: its columns follow the target's own, and every column
	// is named by its table.
	w.joins = st.Joins
	qual := join || len(st.Joins) > 0
	if window {
		w.reserved(st.Columns)
		w.str("SELECT ")
		w.selectColumns(st.Columns, false)
		w.joinColumnsOuter()
		if join {
			w.str(", ")
			w.ident(eachOwner)
		}
		w.str(" FROM (")
	}
	w.str("SELECT ")
	w.selectColumns(st.Columns, qual)
	if window {
		w.joinColumnsAs()
	} else {
		w.joinColumns()
	}
	if join {
		w.str(", ")
		w.eachKey(c)
		w.str(" AS ")
		w.ident(eachOwner)
	}
	if window {
		w.str(", ROW_NUMBER() OVER (PARTITION BY ")
		w.eachKey(c)
		w.orderBy(st.OrderBy, qual)
		w.str(") AS ")
		w.ident(eachRank)
	}
	w.eachFrom(st)
	if window {
		w.str(") AS ")
		w.ident(eachRows)
		w.str(" WHERE ")
		w.ident(eachRank)
		w.str(" <= ")
		w.plainArg(c.Limit)
		w.str(" ORDER BY ")
		w.ident(eachRank)
	} else {
		w.orderBy(st.OrderBy, qual)
	}
	w.selectTail(st)
}

// eachCount writes CountEach's statement: SELECT <owner key>, COUNT(*) …
// GROUP BY <owner key>, a row for each owner with rows. An ordering a Rewrite
// hook sets is not written: the rows are counts, one per owner.
func (w *writer) eachCount(st *Statement) {
	w.joins = st.Joins
	w.str("SELECT ")
	w.eachKey(st.Each)
	w.str(", COUNT(*)")
	w.eachFrom(st)
	w.str(" GROUP BY ")
	w.eachKey(st.Each)
	w.selectTail(st)
}

// reserved refuses a selected column (every column when cs is nil) named as
// one of the window's aliases.
func (w *writer) reserved(cs []int) {
	n := len(cs)
	if cs == nil {
		n = len(w.in.Columns)
	}
	for i := range n {
		c := i
		if cs != nil {
			c = cs[i]
		}
		name := w.in.Columns[c].Name
		for j := range w.joins {
			for k := range w.joins[j].Link.Target.Columns {
				if name == joinColumnAlias(j, k) {
					w.fail(fmt.Errorf("velox: %s: the column %q has the name of an alias velox gives a joined column in a per-owner read", w.in.Name, name))
				}
			}
		}
		if name == eachRank || name == eachOwner {
			w.fail(fmt.Errorf("velox: %s: the column %q has the name of an alias velox gives a per-owner read; it cannot be read with Rel.LimitEach", w.in.Name, name))
		}
	}
}

// eachFrom writes a per-owner read's FROM and WHERE: the statement's table,
// joined to the join entity for a many-to-many read, its rows limited to the
// owners' keys, and the statement's conditions, qualified by the table when
// it joins.
//
// A join entity that is unique on its owner and target columns (its primary
// key, or a unique index, holds only them) is joined as it is. Any other may
// hold a link twice; it is joined as SELECT DISTINCT over the two columns of
// the owners' rows, so that a target is each owner's once, as a plain With
// loads it, and takes one rank or one count. The middle entity of an
// edge.Via with Read conditions is joined so too, with its conditions.
func (w *writer) eachFrom(st *Statement) {
	c := st.Each
	w.str(" FROM ")
	w.table()
	keysWritten := false
	switch {
	case c.Recursive:
		w.eachWalk(c)
		keysWritten = true
	case c.Join != nil:
		w.str(" JOIN ")
		in := w.in
		w.in = c.Join
		if pairUnique(c.Join, c.JoinOwner, c.JoinTarget) && len(c.JoinOn) == 0 {
			w.table()
		} else {
			w.str("(SELECT DISTINCT ")
			w.col(int32(c.JoinOwner))
			w.str(", ")
			w.col(int32(c.JoinTarget))
			w.str(" FROM ")
			w.table()
			w.str(" WHERE ")
			w.eachKeys(c, func() { w.col(int32(c.JoinOwner)) })
			outer := w.alias
			w.alias = "" // the conditions name the join entity's table
			for _, p := range c.JoinOn {
				w.str(" AND ")
				w.filterPred(p.n)
			}
			w.alias = outer
			w.str(")")
			keysWritten = true
		}
		w.in = in
		w.str(" AS ")
		w.ident(eachJoin)
		w.str(" ON ")
		w.ident(eachJoin)
		w.str(".")
		w.ident(c.Join.Columns[c.JoinTarget].Name)
		w.str(" = ")
		w.table()
		w.str(".")
		w.col(int32(c.Target))
	}
	w.joinClauses()
	sep := " WHERE "
	if !keysWritten {
		w.str(sep)
		w.eachKeys(c, func() { w.eachKey(c) })
		sep = " AND "
	}
	w.qualify = c.Join != nil || len(w.joins) > 0
	for _, p := range st.Where {
		w.str(sep)
		w.filterPred(p.n)
		sep = " AND "
	}
	w.qualify = false
}

// eachWalk writes the join of a recursive Via's per-owner read: the walk
// from the owners' keys (walk), each reached row with the key it was
// reached from, joined to the statement's table by its primary key:
//
//	JOIN (WITH RECURSIVE vx_t1(vx_root, vx_node, vx_next) AS (…)
//	SELECT vx_root, vx_node FROM vx_t1) AS vx_j ON vx_j.vx_node = t.id
//
// A row is reached once from each owner key, so the pairs are distinct.
func (w *writer) eachWalk(c *EachClause) {
	depth := w.depth
	l := Link{Join: w.in, JoinOwner: c.JoinOwner, JoinTarget: c.JoinTarget, Next: c.Next, JoinOn: make([]Node, len(c.JoinOn))}
	for i, p := range c.JoinOn {
		l.JoinOn[i] = p.n
	}
	w.str(" JOIN (")
	name := w.walk(l, true, true, func(first string) {
		w.eachKeys(c, func() { w.walkCol(first, c.JoinOwner) })
	})
	w.str("SELECT ")
	w.ident(walkRoot)
	w.str(", ")
	w.ident(walkNode)
	w.str(" FROM ")
	w.ident(name)
	w.str(") AS ")
	w.ident(eachJoin)
	w.str(" ON ")
	w.ident(eachJoin)
	w.str(".")
	w.ident(walkNode)
	w.str(" = ")
	w.table()
	w.str(".")
	w.col(int32(c.Target))
	w.depth = depth
}

// eachKeys writes the condition that a row is an owner's: the column key
// writes IN the owners' keys, or = ANY of their array (arrayIn), or 1 = 0
// when there are none.
func (w *writer) eachKeys(c *EachClause, key func()) {
	if len(c.Keys) == 0 {
		w.str("1 = 0")
		return
	}
	key()
	if w.arrayIn(c.Keys) {
		// The owners' keys are values of the join entity's owner column, or
		// of the statement's entity's column c.Column.
		var col *ColumnInfo
		if c.Join != nil {
			col = &c.Join.Columns[c.JoinOwner]
		} else {
			col = &w.in.Columns[c.Column]
		}
		w.arrayArg(false, c.Keys, col)
		return
	}
	w.str(" IN (")
	for i := range inLen(len(c.Keys)) {
		k := c.Keys[min(i, len(c.Keys)-1)]
		if i > 0 {
			w.str(", ")
		}
		if w.track {
			// The owners' keys are values of the join entity's owner column, or
			// of the statement's entity's column c.Column.
			if c.Join != nil {
				w.next = showOf(&c.Join.Columns[c.JoinOwner])
			} else {
				w.next = showOf(&w.in.Columns[c.Column])
			}
		}
		w.arg(k)
	}
	w.str(")")
}

// pairUnique reports whether no two of j's rows can hold one pair of values
// in columns a and b: j's primary key, or a unique index, is made of them.
func pairUnique(j *EntityInfo, a, b int) bool {
	within := func(cols []int) bool {
		for _, c := range cols {
			if c != a && c != b {
				return false
			}
		}
		return len(cols) > 0
	}
	if within(j.PrimaryKey) {
		return true
	}
	for _, ix := range j.Indexes {
		if ix.Unique && within(ix.Columns) {
			return true
		}
	}
	return false
}

// eachKey writes the column that holds a row's owner's key: the join
// entity's, through its alias, or the statement's entity's own.
func (w *writer) eachKey(c *EachClause) {
	if c.Recursive {
		w.ident(eachJoin)
		w.str(".")
		w.ident(walkRoot)
		return
	}
	if c.Join != nil {
		w.ident(eachJoin)
		w.str(".")
		w.ident(c.Join.Columns[c.JoinOwner].Name)
		return
	}
	if len(w.joins) > 0 {
		w.table()
		w.str(".")
	}
	w.col(int32(c.Column))
}
