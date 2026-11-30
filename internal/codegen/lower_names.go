package codegen

import (
	"cmp"
	"fmt"

	"github.com/syssam/velox/plugin"
)

// checkEdgeNames reports each field of e, an entity with the relations
// rels, whose Go name is one an entity with relations declares: Edges, the
// field that holds them, and QueryX, the method that queries the edge X.
func (l *lowerer) checkEdgeNames(e *Entity, rels []*OutRel) {
	for _, f := range e.Fields {
		if f.GoName == "Edges" {
			l.errs = append(l.errs, &Error{Pos: cmp.Or(f.Pos, e.Pos), Schema: e.Name, Where: fieldAt(f.Name), Reason: "its Go name Edges is reserved: it holds the entity's relations"})
		}
		for _, r := range rels {
			if f.GoName == "Query"+r.GoName {
				l.errs = append(l.errs, &Error{Pos: cmp.Or(f.Pos, e.Pos), Schema: e.Name, Where: fieldAt(f.Name), Reason: fmt.Sprintf("its Go name %s is reserved: it is the method that queries edge %s", f.GoName, r.Name)})
			}
		}
	}
}

// checkDeclared reports each name the package declares at its top level
// that collides with another.
func (l *lowerer) checkDeclared(joins []*join) {
	// Every name the package declares at its top level.
	declared := map[string]string{}
	add := func(name, kind, schema string, at loc) bool {
		if old, ok := declared[name]; ok {
			l.errs = append(l.errs, &Error{Pos: at.pos, Schema: schema, Where: at.where, Reason: fmt.Sprintf("%s %s collides with %s %s", kind, name, old, name)})
			return false
		}
		declared[name] = kind
		return true
	}
	for _, e := range l.g.Entities {
		add(e.Name, "schema", e.Name, loc{pos: e.Pos})
	}
	// The names that follow from one that collides are not reported again.
	joinOK := make([]bool, len(joins))
	for i, j := range joins {
		joinOK[i] = add(j.ent.Name, "join entity", j.owner, j.at)
	}
	// velox.go names each entity in a constant, TypeX.
	for _, e := range l.g.Entities {
		add(typePrefix+e.Name, "type constant", e.Name, loc{pos: e.Pos})
	}
	for i, j := range joins {
		if joinOK[i] {
			add(typePrefix+j.ent.Name, "type constant", j.owner, j.at)
		}
	}
	for _, c := range l.checkList {
		add(c.check.Func, "enum validator", c.schema, c.at)
	}
	enumOK := make([]bool, len(l.enums))
	for i, d := range l.enums {
		enumOK[i] = add(d.enum.Type, "enum type", d.schema, d.at)
	}
	for i, d := range l.enums {
		for _, c := range d.enum.Consts {
			if enumOK[i] {
				add(c, "enum constant", d.schema, d.at)
			}
		}
	}
	// An entity with relations declares XEdges, the struct that holds them,
	// and holds it in its field Edges.
	for _, e := range l.g.Entities {
		o := l.state[e.Name].out
		if len(o.Rels) == 0 {
			continue
		}
		add(e.Name+"Edges", "edges type", e.Name, loc{pos: e.Pos})
		l.checkEdgeNames(e, o.Rels)
	}
	for _, e := range l.g.Entities {
		add(plugin.GoPlural(e.Name), "handles variable", e.Name, loc{pos: e.Pos})
	}
	for i, j := range joins {
		if joinOK[i] {
			add(j.ent.Handles, "handles variable", j.owner, j.at)
		}
	}
	// Each handles variable has a type of its own, XHandles.
	for _, e := range l.g.Entities {
		add(e.Name+"Handles", "handles type", e.Name, loc{pos: e.Pos})
	}
	for i, j := range joins {
		if joinOK[i] {
			add(j.ent.Name+"Handles", "handles type", j.owner, j.at)
		}
	}
	// The unexported names: each entity's meta variable, descriptor
	// function and the constants of its columns and edges.
	for _, e := range l.g.Entities {
		addUnexported(add, l.state[e.Name].out, e.Name, loc{pos: e.Pos})
	}
	for i, j := range joins {
		if joinOK[i] {
			addUnexported(add, j.ent, j.owner, j.at)
		}
	}
}

// addUnexported adds the unexported names renderEntity declares for o.
func addUnexported(add func(name, kind, schema string, at loc) bool, o *OutEntity, schema string, at loc) {
	id := camel(o.Label)
	add(id+"Meta", "meta variable", schema, at)
	add(id+"Descriptor", "descriptor function", schema, at)
	for i, f := range o.Fields {
		w := at
		if w.where == "" {
			w.where = fieldAt(f.Name)
		}
		add(colConst(o, i), "column constant", schema, w)
	}
	for i, r := range o.Rels {
		w := at
		if w.where == "" {
			w.where = edgeAt(r.Name)
		}
		add(edgeConst(o, i), "edge constant", schema, w)
	}
}

// checkJoinTables reports a join table that is also an entity's table.
func (l *lowerer) checkJoinTables(joins []*join) {
	// A join table is not an entity's table.
	for _, j := range joins {
		for _, e := range l.g.Entities {
			if e.Table == j.ent.Table && e.TableSchema == j.ent.TableSchema {
				l.errs = append(l.errs, &Error{Pos: j.at.pos, Schema: j.owner, Where: j.at.where, Reason: fmt.Sprintf("join table %s is also the table of schema %s", j.ent.Table, e.Name)})
			}
		}
	}
}

// checkLabels reports two entities that share a label.
func (l *lowerer) checkLabels() {
	// The generated functions of an entity are named by its label, so no two
	// entities share one.
	labels := map[string]string{}
	for _, o := range l.out.Entities {
		if old, ok := labels[o.Label]; ok && old != o.Name { // one name is reported as a collision already
			schema, at := o.Name, loc{}
			if e := l.g.Entity(o.Name); e != nil {
				at.pos = e.Pos
			}
			if j := l.joins[o.Table]; o.Join && j != nil {
				schema, at = j.owner, j.at
			}
			l.errs = append(l.errs, &Error{Pos: at.pos, Schema: schema, Where: at.where, Reason: fmt.Sprintf("%s %s has label %s, which is also %s's", kindOf(o), o.Name, o.Label, old)})
			continue
		}
		labels[o.Label] = o.Name
	}
}

func kindOf(o *OutEntity) string {
	if o.Join {
		return "join entity"
	}
	return "schema"
}
