package sdl

import (
	"fmt"

	"github.com/syssam/velox/contrib/graphql"
	"github.com/syssam/velox/plugin"
)

// WithVias is m with each entity's edge.Via edges appended to its Edges,
// in the order of its Vias, as velox-gen appends them to the entity's
// relations: the index of a Via in Edges is its relation's. A Via so
// appended is an edge with no key, which is unique when the Via is, and
// isVia tells it apart. m itself is returned when no entity has a Via,
// or when its Vias are already appended; m is never changed.
func WithVias(m *plugin.Model) *plugin.Model {
	if m == nil {
		return nil
	}
	var out *plugin.Model
	for i, e := range m.Entities {
		if len(e.Vias) == 0 || viasAppended(e) {
			continue
		}
		if out == nil {
			c := *m
			c.Entities = append([]*plugin.Entity{}, m.Entities...)
			out = &c
		}
		c := *e
		c.Edges = append(make([]*plugin.Edge, 0, len(e.Edges)+len(e.Vias)), e.Edges...)
		for _, v := range e.Vias {
			kind := plugin.O2M
			if v.Unique {
				kind = plugin.M2O
			}
			c.Edges = append(c.Edges, &plugin.Edge{
				Name: v.Name, GoName: v.GoName, Target: v.Target, Kind: kind, Unique: v.Unique,
				Comment: v.Comment, Annotations: v.Annotations,
			})
		}
		out.Entities[i] = &c
	}
	if out == nil {
		return m
	}
	return out
}

// viasAppended reports whether e's Edges end with its Vias. A Via's name
// is no declared edge's, which velox-gen checks, so the names tell.
func viasAppended(e *plugin.Entity) bool {
	n := len(e.Edges) - len(e.Vias)
	if n < 0 {
		return false
	}
	for k, v := range e.Vias {
		if e.Edges[n+k].Name != v.Name {
			return false
		}
	}
	return true
}

// isVia reports whether e's edge i is an edge.Via that WithVias appended:
// a read-only edge, in no input, filter or order.
func isVia(e *plugin.Entity, i int) bool { return i >= len(e.Edges)-len(e.Vias) }

// viaRefused is the error of an annotation a Via's edge cannot take, nil
// when it takes a's: a Via is read only, so it has no inputs, and velox-gen
// writes no filter or order by it.
func viaRefused(e *plugin.Entity, i int, a graphql.Annotation) error {
	if !isVia(e, i) {
		return nil
	}
	where := "schema " + e.Name + ", edge " + e.Edges[i].Name
	switch {
	case a.WhereEdge:
		return fmt.Errorf("%s: graphql.WhereEdge on a Via: velox-graphql writes no filter by a Via; filter by the edges it is derived from", where)
	case a.OrderField != "":
		return fmt.Errorf("%s: graphql.OrderField on a Via: velox-graphql writes no order by a Via; order by the edges it is derived from", where)
	case len(a.OrderVia) > 0:
		return fmt.Errorf("%s: graphql.OrderVia on a Via: velox-graphql writes no order by a Via; order by the edges it is derived from", where)
	}
	return nil
}
