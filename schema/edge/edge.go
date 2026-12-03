// Package edge declares the relations between schemas. An edge is declared
// with To on the schema that owns it, and with From on the schema that holds
// the inverse. Both name the target schema by its Type method expression:
//
//	edge.To("posts", Post.Type)
//	edge.From("author", User.Type).Ref("posts").Unique()
//
// Via declares a read-only edge derived from declared ones: a filtered
// edge, an edge through another schema's edge, or, Recursive, an edge of a
// schema to itself followed at any depth.
//
// The package imports the descriptors, the schema package, velox, whose
// Predicate Via's Where takes, and the standard library.
package edge

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/syssam/velox"
	"github.com/syssam/velox/schema"
	"github.com/syssam/velox/schema/internal/desc"
)

// typ returns the name and the package path of the schema type that t, a
// method expression such as Post.Type, names.
func typ(t any) (name, pkg string, ok bool) {
	rt := reflect.TypeOf(t)
	if rt == nil || rt.Kind() != reflect.Func || rt.NumIn() != 1 {
		return "", "", false
	}
	in := rt.In(0)
	if in.Kind() != reflect.Struct || in.Name() == "" || in.PkgPath() == "" {
		return "", "", false
	}
	return in.Name(), in.PkgPath(), true
}

// newEdge returns the descriptor of an edge to the schema t names, declared
// at pc. A t that is not a schema's Type method expression is a misuse, in
// the descriptor's Errs.
func newEdge(name string, t any, inverse bool, pc uintptr) *desc.Edge {
	d := &desc.Edge{Name: name, Inverse: inverse, PC: pc}
	typeName, pkg, ok := typ(t)
	if !ok {
		d.Errs = append(d.Errs, errors.New("the type must be a schema's Type method expression, such as Post.Type"))
		return d
	}
	d.Type, d.TypePkg = typeName, pkg
	return d
}

// Action is what the database does to the rows that hold a foreign key when the
// row it references is deleted.
type Action string

// The actions OnDelete takes. An edge that sets none is SET NULL when its key
// is NULL-able and NO ACTION otherwise, as in ent. NoAction differs from
// Restrict on PostgreSQL and SQLite, where it may be deferred to the end of
// the transaction.
const (
	Cascade  Action = "CASCADE"
	SetNull  Action = "SET NULL"
	Restrict Action = "RESTRICT"
	NoAction Action = "NO ACTION"
)

// setOnDelete records a on d, or the misuse.
func setOnDelete(d *desc.Edge, a Action) {
	switch a {
	case Cascade, SetNull, Restrict, NoAction:
		d.OnDelete = string(a)
	default:
		d.Errs = append(d.Errs, fmt.Errorf("OnDelete(%q) is not edge.Cascade, edge.SetNull, edge.Restrict or edge.NoAction", string(a)))
	}
}

// setThrough records the edge schema t names, under name, on d, or the
// misuse.
func setThrough(d *desc.Edge, name string, t any) {
	if name == "" {
		d.Errs = append(d.Errs, errors.New("Through needs the name of the edge to the edge schema"))
		return
	}
	typeName, pkg, ok := typ(t)
	if !ok {
		d.Errs = append(d.Errs, errors.New("the type of Through must be a schema's Type method expression, such as Membership.Type"))
		return
	}
	d.Through = &desc.Through{Name: name, Type: typeName, TypePkg: pkg}
}

// StorageOption sets where an edge is stored: the table, the columns and the
// constraint symbols.
type StorageOption func(*desc.Edge)

// Table sets the join table of a many-to-many edge. It is refused on any other
// edge, whose foreign key is in the table of the schema that holds it, as in
// ent.
func Table(name string) StorageOption { return func(d *desc.Edge) { d.Table = name } }

// Column sets the foreign-key column of an edge that has one.
func Column(name string) StorageOption { return func(d *desc.Edge) { d.Columns = []string{name} } }

// Columns sets the two columns of a many-to-many join table, as ent reads
// them: to is the column that references the owner of the edge declared with
// To, and from the one that references that edge's target. That holds also
// when the option is given on the inverse edge, declared with From.
func Columns(to, from string) StorageOption {
	return func(d *desc.Edge) { d.Columns = []string{to, from} }
}

// Symbol sets the name of the foreign-key constraint. Without it, the name is
// ent's: <table>_<referenced table>_<assoc edge>, as posts_users_posts.
func Symbol(s string) StorageOption { return func(d *desc.Edge) { d.Symbols = []string{s} } }

// Symbols sets the names of the two foreign-key constraints of a many-to-many
// join table, in the order of Columns. Without them, <join table>_<column>.
func Symbols(to, from string) StorageOption {
	return func(d *desc.Edge) { d.Symbols = []string{to, from} }
}

// AssocBuilder builds an edge declared with To. Its From declares the inverse
// inline, and returns an InverseBuilder.
type AssocBuilder struct{ d *desc.Edge }

// To declares an edge named name from the schema that lists it to the schema t
// names, where t is that schema's Type method expression: Post.Type.
func To(name string, t any) *AssocBuilder {
	return &AssocBuilder{d: newEdge(name, t, false, desc.Caller())}
}

// Unique makes the edge point to at most one row.
func (b *AssocBuilder) Unique() *AssocBuilder { b.d.Unique = true; return b }

// Required makes the edge's implicit foreign key NOT NULL, except on an edge
// to its own schema, as in ent: that key stays NULL-able, with ON DELETE SET
// NULL by default. A key bound to a Field is NOT NULL unless the Field is
// Nillable, on any edge; an Optional bound key on a Required edge is refused.
func (b *AssocBuilder) Required() *AssocBuilder { b.d.Required = true; return b }

// Immutable refuses changes to the edge after create.
func (b *AssocBuilder) Immutable() *AssocBuilder { b.d.Immutable = true; return b }

// Field binds the edge to the foreign-key field of that name.
func (b *AssocBuilder) Field(name string) *AssocBuilder { b.d.Field = name; return b }

// StorageKey sets where the edge is stored.
func (b *AssocBuilder) StorageKey(opts ...StorageOption) *AssocBuilder {
	for _, o := range opts {
		o(b.d)
	}
	return b
}

// OnDelete sets what the database does to the rows holding the edge's foreign
// key when the row they reference is deleted. SetNull needs a NULL-able key:
// the edge not Required, and its field Nillable. With none, a NULL-able key is
// SET NULL and a NOT NULL one NO ACTION. A many-to-many edge has no foreign
// key to act on. Both edges of a relation must agree.
func (b *AssocBuilder) OnDelete(a Action) *AssocBuilder { setOnDelete(b.d, a); return b }

// Through makes the schema t names the edge schema of a many-to-many edge:
// its table holds the links, which have their own ID and fields. The owner
// gains a to-many edge named name to the edge schema. As in ent, the edge
// schema binds the two key fields with two Required to-one edges.
func (b *AssocBuilder) Through(name string, t any) *AssocBuilder {
	setThrough(b.d, name, t)
	return b
}

// Comment sets the edge's documentation.
func (b *AssocBuilder) Comment(s string) *AssocBuilder { b.d.Comment = s; return b }

// Annotations attaches annotations to the edge.
func (b *AssocBuilder) Annotations(as ...schema.Annotation) *AssocBuilder {
	b.d.Annotations = append(b.d.Annotations, as...)
	return b
}

// From declares the inverse of the edge inline, under name, on the target
// schema. The options that follow configure the inverse, and Descriptor still
// returns the whole edge, with the inverse in its Ref.
func (b *AssocBuilder) From(name string) *InverseBuilder {
	b.d.Ref = &desc.Edge{Name: name, Type: b.d.Type, TypePkg: b.d.TypePkg, Inverse: true, RefName: b.d.Name, PC: b.d.PC}
	return &InverseBuilder{d: b.d.Ref, root: b.d}
}

// Descriptor returns the edge's descriptor.
func (b *AssocBuilder) Descriptor() *desc.Edge { return b.d }

// InverseBuilder builds an edge declared with From, or the inverse of an edge
// declared with To(...).From(...).
type InverseBuilder struct {
	d    *desc.Edge // what the options change
	root *desc.Edge // what Descriptor returns; d itself unless the inverse is inline
}

// From declares the edge named name on the schema t names as the inverse of
// the edge that schema declares with To. Ref names that edge.
func From(name string, t any) *InverseBuilder {
	d := newEdge(name, t, true, desc.Caller())
	return &InverseBuilder{d: d, root: d}
}

// Ref names the edge the inverse mirrors, as declared with To on the target
// schema.
func (b *InverseBuilder) Ref(name string) *InverseBuilder { b.d.RefName = name; return b }

// Unique makes the edge point to at most one row.
func (b *InverseBuilder) Unique() *InverseBuilder { b.d.Unique = true; return b }

// Required makes the edge's implicit foreign key NOT NULL, except on an edge
// to its own schema, as in ent: that key stays NULL-able, with ON DELETE SET
// NULL by default. A key bound to a Field is NOT NULL unless the Field is
// Nillable, on any edge; an Optional bound key on a Required edge is refused.
func (b *InverseBuilder) Required() *InverseBuilder { b.d.Required = true; return b }

// Immutable refuses changes to the edge after create.
func (b *InverseBuilder) Immutable() *InverseBuilder { b.d.Immutable = true; return b }

// Field binds the edge to the foreign-key field of that name.
func (b *InverseBuilder) Field(name string) *InverseBuilder { b.d.Field = name; return b }

// StorageKey sets where the edge is stored.
func (b *InverseBuilder) StorageKey(opts ...StorageOption) *InverseBuilder {
	for _, o := range opts {
		o(b.d)
	}
	return b
}

// OnDelete sets what the database does to the rows holding the edge's foreign
// key when the row they reference is deleted. On an inverse declared inline
// with To(...).From(...), it sets the inverse's side. See AssocBuilder.OnDelete.
func (b *InverseBuilder) OnDelete(a Action) *InverseBuilder { setOnDelete(b.d, a); return b }

// Through makes the schema t names the edge schema of the inverse of a
// many-to-many edge: the schema that declares this edge gains a to-many
// edge named name to it. It names the edge schema the assoc edge names. See
// AssocBuilder.Through.
func (b *InverseBuilder) Through(name string, t any) *InverseBuilder {
	setThrough(b.d, name, t)
	return b
}

// Comment sets the edge's documentation.
func (b *InverseBuilder) Comment(s string) *InverseBuilder { b.d.Comment = s; return b }

// Annotations attaches annotations to the edge.
func (b *InverseBuilder) Annotations(as ...schema.Annotation) *InverseBuilder {
	b.d.Annotations = append(b.d.Annotations, as...)
	return b
}

// Descriptor returns the edge's descriptor: for an inverse declared inline, the
// edge declared with To, whose Ref is the inverse.
func (b *InverseBuilder) Descriptor() *desc.Edge { return b.root }

// ViaBuilder builds an edge declared with Via.
type ViaBuilder struct{ d *desc.Edge }

// Via declares the read-only edge name of the schema that lists it,
// derived from the edges path names. It has no column, table or index.
//
// With one name, it is the schema's own edge path[0] narrowed by Where: a
// named filtered edge, such as an author's published posts. Without Where
// it would only repeat the edge, and velox-gen refuses it.
//
//	edge.Via("published_posts", "posts").Where(velox.FieldEQ("published", true))
//
// With two names, path[0] is an edge of the schema and path[1] an edge of
// path[0]'s target: the edge reads path[1]'s targets of every path[0]
// target, as Laravel's hasManyThrough does. Where is optional, and narrows
// the final target. Neither edge may be many-to-many.
//
//	edge.Via("deployments", "environments", "deployments")
//
// The edge is to-one when both edges are, and to-many otherwise. A path of
// no edge or of more than two is refused.
func Via(name string, path ...string) *ViaBuilder {
	d := &desc.Edge{Name: name, Via: append([]string{}, path...), PC: desc.Caller()}
	switch {
	case len(path) == 0:
		d.Errs = append(d.Errs, errors.New("Via needs the edges it is derived from: one edge to filter, or two to go through"))
	case len(path) > 2:
		d.Errs = append(d.Errs, fmt.Errorf("Via goes through at most two edges, not %d", len(path)))
	}
	for i, p := range path {
		if p == "" {
			d.Errs = append(d.Errs, fmt.Errorf("edge %d of Via has no name", i))
		}
	}
	return &ViaBuilder{d: d}
}

// Where narrows the edge's targets to the rows that meet every condition.
// The conditions name the target's columns and edges by their names, as a
// schema's Policy conditions do: velox.FieldEQ("published", true),
// velox.HasEdge("tags"). velox-gen checks the constant names and values,
// and velox applies the conditions to every read of the edge. The zero
// Predicate is refused.
func (b *ViaBuilder) Where(ps ...velox.Predicate) *ViaBuilder {
	for _, p := range ps {
		if velox.IsZero(p) {
			b.d.Errs = append(b.d.Errs, fmt.Errorf("condition %d of Where is the zero Predicate", len(b.d.Where)))
		}
		b.d.Where = append(b.d.Where, p)
	}
	return b
}

// Recursive follows the Via's one edge, of the schema to itself, at any
// depth: the edge's targets, their targets, and so on. Over a to-many
// edge such as children it reads every row below; over a to-one edge such
// as parent, every row above. The edge is to-many either way.
//
//	edge.Via("descendants", "children").Recursive()
//	edge.Via("ancestors", "parent").Recursive()
//
// velox reads the rows in one statement, WITH RECURSIVE, and applies the
// schema's Read policy, interceptors and filters to each step: a row the
// reader cannot see hides every row reached through it. A row reached
// twice, as in a cycle, is read once. Where narrows the rows reached, not
// the walk: a row Where leaves out still leads to the rows past it.
// velox-gen refuses Recursive on a path of two edges, on an edge to
// another schema and on a many-to-many edge, and warns when the column
// each step reads by has no index.
func (b *ViaBuilder) Recursive() *ViaBuilder { b.d.Recursive = true; return b }

// Comment sets the edge's documentation.
func (b *ViaBuilder) Comment(s string) *ViaBuilder { b.d.Comment = s; return b }

// Annotations attaches annotations to the edge.
func (b *ViaBuilder) Annotations(as ...schema.Annotation) *ViaBuilder {
	b.d.Annotations = append(b.d.Annotations, as...)
	return b
}

// Descriptor returns the edge's descriptor.
func (b *ViaBuilder) Descriptor() *desc.Edge { return b.d }
