package engine

import "strconv"

// walk writes the WITH RECURSIVE clause of l, a recursive Via's link
// (Link.Recursive), and returns its table's name: vx_t and the depth it
// takes, so that a walk inside another's conditions has a name of its own.
// The table holds a row for each row of l.Join the walk reaches: its
// primary key (walkNode) and the value the next step matches (walkNext),
// and with root the owner key it was reached from (walkRoot) too.
//
// The first step reads the rows anchor's condition keeps; anchor writes it
// after WHERE, with w on the join entity's row, aliased first. Each later
// step reads the rows whose JoinOwner equals a reached row's Next. on says
// the first step takes l.JoinOn too; every later step does. UNION, not
// UNION ALL, keeps a row once, so a cycle in the data ends the walk.
//
// A step's conditions name its row's columns unqualified, as an EXISTS's
// do. A later step's FROM also holds the walk's table, whose column names
// no target column has (buildRecursive), so they bind to the step's row.
// It leaves w as it found it, but for depth, which its caller restores.
func (w *writer) walk(l Link, root, on bool, anchor func(first string)) string {
	in, alias := w.in, w.alias
	w.depth++
	name := "vx_t" + strconv.Itoa(w.depth)
	w.str("WITH RECURSIVE ")
	w.ident(name)
	w.str("(")
	if root {
		w.ident(walkRoot)
		w.str(", ")
	}
	w.ident(walkNode)
	w.str(", ")
	w.ident(walkNext)
	w.str(") AS (SELECT ")
	w.in = l.Join
	first := "vx" + strconv.Itoa(w.depth)
	if root {
		w.walkCol(first, l.JoinOwner)
		w.str(", ")
	}
	w.walkStep(l, first)
	w.str(" WHERE ")
	w.alias = first
	anchor(first)
	w.in, w.alias = l.Join, first
	if on {
		w.joinOn(l.JoinOn)
	}
	w.depth++
	step := "vx" + strconv.Itoa(w.depth)
	w.str(" UNION SELECT ")
	if root {
		w.ident(name)
		w.str(".")
		w.ident(walkRoot)
		w.str(", ")
	}
	w.walkStep(l, step)
	w.str(" JOIN ")
	w.ident(name)
	w.str(" ON ")
	w.walkCol(step, l.JoinOwner)
	w.str(" = ")
	w.ident(name)
	w.str(".")
	w.ident(walkNext)
	w.alias = step
	for i, c := range l.JoinOn {
		if i == 0 {
			w.str(" WHERE ")
		} else {
			w.str(" AND ")
		}
		w.filterPred(c)
	}
	w.str(") ")
	w.in, w.alias = in, alias
	return name
}

// walkStep writes a step's node and next columns and its FROM: the join
// entity's table, aliased alias.
func (w *writer) walkStep(l Link, alias string) {
	w.walkCol(alias, l.JoinTarget)
	w.str(", ")
	w.walkCol(alias, l.Next)
	w.str(" FROM ")
	w.table()
	w.str(" AS ")
	w.ident(alias)
}

// walkCol writes column col of w.in, qualified by alias.
func (w *writer) walkCol(alias string, col int) {
	w.ident(alias)
	w.str(".")
	w.col(int32(col))
}

// walkNodes writes the condition that the column col of the row aliased
// alias is a row the walk name reached: col IN (SELECT vx_node FROM name).
func (w *writer) walkNodes(alias string, col int, name string) {
	w.walkCol(alias, col)
	w.str(" IN (SELECT ")
	w.ident(walkNode)
	w.str(" FROM ")
	w.ident(name)
	w.str(")")
}

// walkExists writes Has, HasWith and Of on a recursive Via, the OpExists
// n on l. An EXISTS of a relation (n.Col >= 0) walks from the outer row's
// OwnerCol, its first step under JoinOn, and holds the conditions on the
// rows reached, n's kids, the target's Read conditions among them:
//
//	EXISTS (WITH RECURSIVE vx_t1(…) AS (…) SELECT 1 FROM t AS vx3
//	WHERE vx3.id IN (SELECT vx_node FROM vx_t1) AND …)
//
// Of's (n.Col < 0, from OfNode) is the outer row's key IN the walk from
// the owners' keys, whose first step's conditions are n's kids: the keys,
// first, and the target's Read conditions the scope added.
func (w *writer) walkExists(n Node, l Link) {
	owner, outer, depth := w.in, w.alias, w.depth
	if n.Col < 0 {
		w.outerCol(outer, l.OwnerCol, false)
		w.str(" IN (")
		name := w.walk(l, false, false, func(string) {
			for i, k := range n.Kids {
				if i > 0 {
					w.str(" AND ")
				}
				w.filterPred(k)
			}
		})
		w.str("SELECT ")
		w.ident(walkNode)
		w.str(" FROM ")
		w.ident(name)
		w.str(")")
		w.in, w.alias, w.depth = owner, outer, depth
		return
	}
	w.str("EXISTS (")
	name := w.walk(l, false, true, func(first string) {
		w.walkCol(first, l.JoinOwner)
		w.str(" = ")
		w.in = owner
		w.outerCol(outer, l.OwnerCol, false)
	})
	w.depth++
	alias := "vx" + strconv.Itoa(w.depth)
	w.in = l.Target
	w.str("SELECT 1 FROM ")
	w.table()
	w.str(" AS ")
	w.ident(alias)
	w.str(" WHERE ")
	w.walkNodes(alias, l.TargetCol, name)
	w.alias = alias
	for _, k := range n.Kids {
		w.str(" AND ")
		w.filterPred(k)
	}
	w.str(")")
	w.in, w.alias, w.depth = owner, outer, depth
}
