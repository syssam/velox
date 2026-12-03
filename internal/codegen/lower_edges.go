package codegen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/syssam/velox/plugin"
)

// relations lowers the edges of every entity, and makes the join entities of
// the many-to-many ones.
func (l *lowerer) relations() {
	for _, e := range l.g.Entities {
		s := l.state[e.Name]
		for _, ed := range e.Edges {
			at := edgeLoc(ed)
			if reserved[ed.GoName] {
				s.fail(at, "its Go name %s is reserved: it is a method of the entity", ed.GoName)
			}
			t := l.g.Entity(ed.Target)
			if t == nil {
				s.fail(at, "type %s is not a schema of this package", ed.Target)
				continue
			}
			r := &OutRel{GoName: ed.GoName, Name: ed.Name, Target: ed.Target, Many: ed.Rel.Kind == "O2M" || ed.Rel.Kind == "M2M", Writes: "Add", Comment: ed.Comment}
			if ed.Rel.Kind == "M2M" {
				r.Desc = l.through(s, e, t, ed)
			} else {
				ownerCol, targetCol := 0, 0
				if ownFK(ed) {
					ownerCol = fieldIndex(e, ed.Field)
				} else {
					targetCol = fieldIndex(t, ed.Field)
				}
				if ownerCol < 0 || targetCol < 0 {
					s.fail(at, "the foreign key field %q is not a field", ed.Field)
					continue
				}
				switch tf := l.state[t.Name].out.Fields[targetCol]; {
				case ownFK(ed):
					r.Writes = "Set"
				case !tf.Pointer && !tf.NilIsNull:
					r.Writes = t.Name + "." + tf.GoName
				}
				owner, target := colConst(s.out, ownerCol), colConst(l.state[t.Name].out, targetCol)
				r.Desc = fmt.Sprintf("velox.EdgeTo[%s](%q, %s, %s)", t.Name, ed.Name, owner, target)
				if ed.Rel.Kind == "O2O" && ed.Bidi {
					// Both rows hold the key: the core writes the partner's.
					r.Desc = fmt.Sprintf("velox.EdgeBidi[%s](%q, %s, %s)", t.Name, ed.Name, owner, target)
				}
			}
			s.out.Rels = append(s.out.Rels, r)
		}
		for _, v := range e.Vias {
			if r := l.via(s, e, v); r != nil {
				s.out.Rels = append(s.out.Rels, r)
			}
		}
	}
}

// via lowers the edge.Via v of e: an EdgeTo keyed as its edge for a Via of
// one edge, an EdgeThrough its middle entity for a Via of two, made a Via,
// or a RecursiveVia when v is Recursive.
func (l *lowerer) via(s *entState, e *Entity, v *Via) *OutRel {
	at := viaLoc(v)
	if reserved[v.GoName] {
		s.fail(at, "its Go name %s is reserved: it is a method of the entity", v.GoName)
	}
	t := l.g.Entity(v.Target)
	if t == nil {
		s.fail(at, "type %s is not a schema of this package", v.Target)
		return nil
	}
	r := &OutRel{GoName: v.GoName, Name: v.Name, Target: v.Target, Many: !v.Unique, Via: true, Comment: v.Comment}
	owner, target := fieldIndex(e, v.Keys[0]), fieldIndex(t, v.Keys[len(v.Keys)-1])
	tout := l.state[t.Name].out
	if v.Through == "" {
		fn := "Via"
		if v.Recursive {
			fn = "RecursiveVia"
		}
		r.Desc = fmt.Sprintf("velox.%s(velox.EdgeTo[%s](%q, %s, %s), %t)", fn, t.Name, v.Name, colConst(s.out, owner), colConst(tout, target), v.Where > 0)
		return r
	}
	mid := l.g.Entity(v.Through)
	mout := l.state[mid.Name].out
	jo, jt := fieldIndex(mid, v.Keys[1]), fieldIndex(mid, v.Keys[2])
	r.Desc = fmt.Sprintf("velox.Via(velox.EdgeThrough[%s, %s](%q, %s, %s, %s, %s), %t)", mid.Name, t.Name, v.Name,
		colConst(s.out, owner), colConst(mout, jo), colConst(mout, jt), colConst(tout, target), v.Where > 0)
	return r
}

// through writes the expression of the many-to-many edge ed of e, making its
// join entity when no edge has yet.
func (l *lowerer) through(s *entState, e, t *Entity, ed *Edge) string {
	if ed.Rel.EdgeSchema != "" {
		return l.edgeSchema(s, t, ed)
	}
	at := edgeLoc(ed)
	// The join entity's columns are the assoc edge's owner's, then its
	// target's. An inverse edge lists them the other way round.
	owner, target, cols := e, t, ed.Rel.Columns
	if ed.Inverse {
		owner, target, cols = t, e, []string{ed.Rel.Columns[1], ed.Rel.Columns[0]}
	}
	j := l.joins[ed.Rel.Table]
	if j == nil {
		// The join table's name is already a plural, so the entity is
		// named by its singular and the handles by the table itself:
		// category_children gives CategoryChild and CategoryChildren,
		// user_data UserDatum and UserData. A table whose singular is
		// itself, such as user_group, takes GoPlural's handles.
		name := plugin.GoName(plugin.Singular(ed.Rel.Table))
		handles := plugin.GoName(ed.Rel.Table)
		if handles == name {
			handles = plugin.GoPlural(name)
		}
		if !ident(name) {
			s.fail(at, "join table %s has no Go name for its entity", ed.Rel.Table)
			name = "Join"
		}
		js := &entState{l: l, name: name, pos: ed.Pos, paths: map[string]string{}}
		if owner.TableSchema != target.TableSchema {
			s.fail(at, "join table %s lies between tables in different schemas (%q and %q)", ed.Rel.Table, owner.TableSchema, target.TableSchema)
		}
		js.out = &OutEntity{
			TableSchema: owner.TableSchema, Name: name, Label: plugin.Snake(name), Handles: handles, Table: ed.Rel.Table,
			PrimaryKey: []int{0, 1}, Join: true, Bidi: ed.Bidi, Bound: l.cfg.Bound[name],
		}
		for i, ent := range []*Entity{owner, target} {
			id := ent.Fields[0]
			f := &Field{Name: cols[i], Type: id.Type, GoType: id.GoType, GoName: plugin.GoName(cols[i]), Column: cols[i]}
			js.out.Fields = append(js.out.Fields, js.field(nil, i, f))
		}
		// Errors name the assoc edge, whichever of the pair makes the entity first.
		j = &join{ent: js.out, st: js, owner: owner.Name, at: at}
		if ed.Inverse {
			j.at = loc{edgeAt(ed.Ref), ed.Pos}
			if ref := t.Edge(ed.Ref); ref != nil && ref.Pos != "" {
				j.at.pos = ref.Pos
			}
		}
		l.joins[ed.Rel.Table] = j
	} else {
		for i, ent := range []*Entity{owner, target} {
			if f := j.ent.Fields[i]; f.Column != cols[i] || f.ElemType != l.state[ent.Name].out.Fields[0].ElemType {
				s.fail(at, "join table %s is also declared with other columns or ID types, by %s", ed.Rel.Table, j.owner)
				break
			}
		}
	}
	// This edge's own columns, as seen from it.
	jo, jt := slices.IndexFunc(j.ent.Fields, func(f *OutField) bool { return f.Column == ed.Rel.Columns[0] }),
		slices.IndexFunc(j.ent.Fields, func(f *OutField) bool { return f.Column == ed.Rel.Columns[1] })
	if jo < 0 || jt < 0 {
		jo, jt = 0, 1 // reported above
	}
	return fmt.Sprintf("velox.EdgeThrough[%s, %s](%q, %s, %s, %s, %s)", j.ent.Name, t.Name, ed.Name,
		colConst(s.out, 0), colConst(j.ent, jo), colConst(j.ent, jt), colConst(l.state[t.Name].out, 0))
}

// edgeSchema writes the expression of the many-to-many edge ed whose links
// the edge schema named by ed.Rel.EdgeSchema holds: its entity stands where
// a join entity would, and the columns Add cannot fill follow the keys.
func (l *lowerer) edgeSchema(s *entState, t *Entity, ed *Edge) string {
	es := l.g.Entity(ed.Rel.EdgeSchema)
	jo, jt := columnIndex(es, ed.Rel.Columns[0]), columnIndex(es, ed.Rel.Columns[1])
	out := l.state[es.Name].out
	args := []string{colConst(s.out, 0), colConst(out, jo), colConst(out, jt), colConst(l.state[t.Name].out, 0)}
	for _, i := range unfilled(es, jo, jt) {
		args = append(args, colConst(out, i))
	}
	return fmt.Sprintf("velox.EdgeThrough[%s, %s](%q, %s)", es.Name, t.Name, ed.Name, strings.Join(args, ", "))
}

// unfilled are the columns of the edge schema es, other than its keys jo and
// jt, that an insert of a row Add makes cannot fill: a field that is
// required and has no default of any kind, and a key that velox neither
// generates nor fills with a DefaultFunc. An Optional field is written as
// its zero (ADR 0090); an Optional JSON field and a Nillable one have a
// default or NULL; a Version starts at its zero. A database default fills
// the column only when it is declared for every dialect.
func unfilled(es *Entity, jo, jt int) []int {
	var cols []int
	for i, f := range es.Fields {
		filled := f.Optional || f.Nillable || f.Pointer || f.Default != nil || f.DefaultFunc || f.Version || everyDialect(f.SchemaDefault)
		if i == 0 {
			filled = filled || f.AutoID || integer(f.Type)
		}
		if i != jo && i != jt && !filled {
			cols = append(cols, i)
		}
	}
	return cols
}
