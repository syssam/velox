package codegen

import (
	"fmt"
	"slices"

	"github.com/syssam/velox/internal/codegen/loadjson"
	"github.com/syssam/velox/plugin"
)

// viaLoc is the element an Error about the Via v names.
func viaLoc(v *Via) loc { return loc{edgeAt(v.Name), v.Pos} }

// resolveVias resolves the edge.Via edges of every entity, after the
// relations and their keys (step 3b): each names declared edges, whose
// keys are its own.
func (b *builder) resolveVias() {
	for _, n := range b.nodes {
		for _, le := range n.vias {
			v := &Via{
				Name: le.Name, GoName: plugin.GoName(le.Name), Path: le.Via, Where: le.Where, Recursive: le.Recursive,
				Comment: le.Comment, Annotations: le.Annotations, Pos: le.Pos,
			}
			if b.resolveVia(n, v) {
				n.ent.Vias = append(n.ent.Vias, v)
			}
		}
	}
}

// resolveVia sets v's target, uniqueness and keys from its path, the edges
// of n it is derived from, and reports whether it could (rules 71 to 76).
func (b *builder) resolveVia(n *node, v *Via) bool {
	e := n.ent
	if len(v.Path) == 0 || len(v.Path) > 2 {
		return false // the loader reported it
	}
	first := n.edge(v.Path[0])
	if first == nil {
		b.fail(71, e.Name, viaLoc(v), "Via names no edge %q of %s%s", v.Path[0], e.Name, suggest(v.Path[0], n.edgeNames()))
		return false
	}
	if v.Recursive && !b.recursiveVia(n, v, first) {
		return false
	}
	hops := []*edgeState{first}
	if len(v.Path) == 2 {
		mid := first.target
		if mid == nil {
			return false // rule 5
		}
		second := mid.edge(v.Path[1])
		if second == nil {
			b.fail(71, e.Name, viaLoc(v), "Via's second edge %q is no edge of %s, the target of %s%s", v.Path[1], mid.ent.Name, v.Path[0], suggest(v.Path[1], mid.edgeNames()))
			return false
		}
		hops = append(hops, second)
	} else if v.Where == 0 && !v.Recursive {
		b.fail(73, e.Name, viaLoc(v), "a Via of one edge, %s, without Where is that edge again; narrow it with Where, or use the edge", v.Path[0])
		return false
	}
	v.Unique = true
	for _, h := range hops {
		switch h.ed.Rel.Kind {
		case "M2M":
			b.fail(72, e.Name, viaLoc(v), "Via goes through %s.%s, a many-to-many edge; a Via goes through edges whose foreign key is on one of their two tables", h.owner.ent.Name, h.ed.Name)
			return false
		case "":
			return false // the edge's own error
		}
		if h.target == nil {
			return false // rule 5
		}
		owner, target := hopKeys(h)
		if owner == "" || target == "" {
			return false // the foreign key's own error
		}
		v.Keys = append(v.Keys, owner, target)
		v.Unique = v.Unique && h.ed.Unique && !v.Recursive
	}
	last := hops[len(hops)-1]
	v.Target = last.target.ent.Name
	if len(hops) == 2 {
		v.Through = first.target.ent.Name
	}
	return true
}

// recursiveVia reports whether v, a Recursive Via of n whose first edge is
// first, follows one edge of n's entity to itself that is not
// many-to-many (rules 74 to 76).
func (b *builder) recursiveVia(n *node, v *Via, first *edgeState) bool {
	e := n.ent
	switch {
	case len(v.Path) == 2:
		b.fail(74, e.Name, viaLoc(v), "a Recursive Via follows one edge of %s to itself, not a path of two; walk %s, then read %s", e.Name, v.Path[0], v.Path[1])
		return false
	case first.ed.Rel.Kind == "M2M":
		b.fail(76, e.Name, viaLoc(v), "a Recursive Via follows %s.%s, a many-to-many edge; it follows an edge whose foreign key is on %s's table", e.Name, first.ed.Name, e.Name)
		return false
	case first.target != nil && first.target != n:
		b.fail(75, e.Name, viaLoc(v), "a Recursive Via follows an edge of %s to itself, and %s is to %s", e.Name, first.ed.Name, first.target.ent.Name)
		return false
	}
	return true
}

// hopKeys are the fields, by name, of the owner and of the target of the
// edge s, which is not many-to-many, whose values are equal for a related
// pair: the foreign key on the side that holds it, and the other side's ID.
func hopKeys(s *edgeState) (owner, target string) {
	ed, t := s.ed, s.target.ent
	if ed.Field == "" {
		return "", ""
	}
	if ownFK(ed) {
		return ed.Field, t.Fields[0].Name
	}
	return s.owner.ent.Fields[0].Name, ed.Field
}

// validateVias checks the names of n's Vias as validateEdges and
// validateNames check an edge's: unique among the edges and Vias (rule
// 3), a Go name that is no field's (rule 4), an identifier unique among the
// edges' and Vias' Go names (rule 30), and ASCII (rule 56).
func (b *builder) validateVias(n *node) {
	e := n.ent
	seen := map[string]bool{}
	goNames := map[string]string{}
	for _, ed := range e.Edges {
		seen[ed.Name] = true
		goNames[ed.GoName] = ed.Name
	}
	for _, le := range n.vias {
		v := &Via{Name: le.Name, GoName: plugin.GoName(le.Name), Pos: le.Pos}
		at := viaLoc(v)
		if seen[v.Name] {
			b.fail(3, e.Name, at, "declared twice")
			continue
		}
		seen[v.Name] = true
		if !ascii(v.Name) {
			b.fail(56, e.Name, at, "its name is not ASCII, and velox derives Go names from it: rename it")
		}
		for _, f := range e.Fields {
			if f.GoName == v.GoName {
				b.fail(4, e.Name, at, "its Go name %s is also field %q's", v.GoName, f.Name)
				break
			}
		}
		switch other, ok := goNames[v.GoName]; {
		case !ident(v.GoName):
			b.fail(30, e.Name, at, "its Go name %s is not a Go identifier", shown(v.GoName))
		case ok:
			b.fail(30, e.Name, at, "its Go name %s is also edge %q's", v.GoName, other)
		}
		goNames[v.GoName] = v.Name
	}
}

// viaEdges splits les, a schema's edges, into its declared edges and its
// edge.Via edges.
func viaEdges(les []*loadjson.Edge) (edges, vias []*loadjson.Edge) {
	for _, le := range les {
		if le.Via != nil {
			vias = append(vias, le)
		} else {
			edges = append(edges, le)
		}
	}
	return edges, vias
}

// RecursiveViaWarnings returns a warning for each Recursive Via whose walk
// reads rows by a column no index starts with: each step of the walk then
// scans the table. The column is the edge's key on the rows reached, such
// as children's parent_id; parent's is the primary key. A Unique field's
// column is indexed. velox-gen adds no index, as it adds none for a
// foreign key (ADR 0114). Each warning is "<pos>: schema X: <element>:
// reason", as an Error prints.
func RecursiveViaWarnings(g *Graph) []string {
	var out []string
	for _, e := range g.Entities {
		for _, v := range e.Vias {
			if !v.Recursive || len(v.Keys) != 2 {
				continue
			}
			f := e.Field(v.Keys[1])
			if f == nil || f == e.Fields[0] || f.Unique || slices.ContainsFunc(e.Indexes, func(ix *Index) bool {
				return len(ix.Columns) > 0 && ix.Columns[0] == f.Column
			}) {
				continue
			}
			out = append(out, (&Error{Pos: v.Pos, Schema: e.Name, Where: edgeAt(v.Name),
				Reason: fmt.Sprintf("each step of the Recursive Via reads %s by its column %s, which no index starts with, so each step scans the table; "+
					"declare index.Fields(%q) in %s's Indexes", e.Name, f.Column, f.Name, e.Name)}).Error())
		}
	}
	return out
}
