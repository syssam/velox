// Package codegen resolves the model of a schema package into a Graph: the
// entities with their tables, Go names, IDs, relations and foreign keys. Build
// also checks the rules a model must keep. velox-gen describes the Graph and
// generates code from it.
package codegen

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/syssam/velox/internal/codegen/loadjson"
)

// Graph is the resolved model of one schema package.
type Graph struct {
	Package  string    `json:"package"`  // the schema package's import path
	Entities []*Entity `json:"entities"` // sorted by Name
}

// Entity is one schema, resolved.
type Entity struct {
	Name        string                     `json:"name"`
	Label       string                     `json:"label"` // plugin.Snake(Name)
	Table       string                     `json:"table"`
	TableSchema string                     `json:"table_schema,omitempty"`
	Fields      []*Field                   `json:"fields"` // Fields[0] is the ID; then the model's order; then implicit foreign keys
	Edges       []*Edge                    `json:"edges"`
	Vias        []*Via                     `json:"vias,omitempty"` // the edge.Via edges, in declaration order, after Edges in the generated code
	Indexes     []*Index                   `json:"indexes,omitempty"`
	Annotations map[string]json.RawMessage `json:"annotations,omitempty"`
	EdgeSchema  bool                       `json:"edge_schema,omitempty"` // a many-to-many relation's links are its rows, as edge.Through names it

	// Pos is the file:line that stands for the schema in its errors, as
	// loadjson.Schema's; it is not part of the model's JSON.
	Pos string `json:"-"`

	// Mixins are the values of the schema's Mixin method, and Pointer says
	// the schema implements schema.Interface only through a pointer. They
	// are for velox-gen's binding of mixin behaviour, not the model's JSON.
	Mixins  []loadjson.Mixin `json:"-"`
	Pointer bool             `json:"-"`
}

// Field is a field of an entity: a field of the model, the ID velox adds when
// the schema declares none, or a foreign key velox adds for an edge.
//
// Position, from loadjson.Field, is meaningful only for a declared field: one
// with !AutoID && Implicit == "". The ID velox adds and the implicit foreign
// keys have no position in the schema and leave it zero.
//
// Pos is the file:line that declares the field, for errors: for the ID velox
// adds, the schema's; for an implicit foreign key, its edge's. It is kept out of
// the JSON, so that describe -json and the generated files do not depend on
// the checkout's path. MarshalJSON leaves out the embedded loadjson.Field's
// Pos too, which a json:"-" tag here would not hide.
type Field struct {
	loadjson.Field
	Pos      string `json:"-"`
	GoName   string `json:"go_name"`
	Column   string `json:"column"`
	Pointer  bool   `json:"pointer,omitempty"`  // Nillable: the Go field is a pointer, unless its type's zero value is nil already
	AutoID   bool   `json:"auto_id,omitempty"`  // the ID velox added
	Implicit string `json:"implicit,omitempty"` // the edge whose foreign key this field holds, when velox added it
}

// Edge is an edge of an entity, with its relation resolved.
type Edge struct {
	Name        string                     `json:"name"`
	GoName      string                     `json:"go_name"`
	Target      string                     `json:"target"`
	Unique      bool                       `json:"unique,omitempty"`
	Required    bool                       `json:"required,omitempty"`
	Inverse     bool                       `json:"inverse,omitempty"`
	Bidi        bool                       `json:"bidi,omitempty"`
	KeyOnAssoc  bool                       `json:"key_on_assoc,omitempty"` // a one-to-one pair to its own schema whose assoc edge binds the key field: the assoc's row holds the key
	Ref         string                     `json:"ref,omitempty"`          // the paired edge on Target
	Rel         Rel                        `json:"rel"`
	Field       string                     `json:"field,omitempty"`     // the foreign-key field, on whichever entity's table holds the column; "" for M2M
	Immutable   bool                       `json:"immutable,omitempty"` // the edge cannot be changed after create
	Symbols     []string                   `json:"symbols,omitempty"`   // the foreign-key constraint names: one, or two for M2M
	Through     string                     `json:"through,omitempty"`   // on an M2M edge that declares edge.Through, the name of its edge to the edge schema
	Comment     string                     `json:"comment,omitempty"`
	Annotations map[string]json.RawMessage `json:"annotations,omitempty"`
	Pos         string                     `json:"-"` // the file:line that declares the edge, for errors
}

// Via is an edge.Via of an entity: a read-only edge derived from declared
// edges, with no column, table or index.
type Via struct {
	Name   string   `json:"name"`
	GoName string   `json:"go_name"`
	Target string   `json:"target"`
	Path   []string `json:"path"`             // the edges it is derived from: one of the entity, or one of it and one of that edge's target
	Unique bool     `json:"unique,omitempty"` // every edge of Path is to-one
	Where  int      `json:"where,omitempty"`  // the number of its Where conditions, which velox reads from the schema
	// Recursive says its one edge, of the entity to itself, is followed at
	// any depth; it is then to-many.
	Recursive bool `json:"recursive,omitempty"`
	// Through is the middle entity of a Via of two edges: the first edge's
	// target. "" for a Via of one edge.
	Through string `json:"through,omitempty"`
	// Keys are the fields that key it, by name: the entity's and the
	// target's for a Via of one edge; for two, the entity's, then the
	// middle entity's that equals it, the middle entity's that the
	// target's equals, and the target's.
	Keys        []string                   `json:"keys"`
	Comment     string                     `json:"comment,omitempty"`
	Annotations map[string]json.RawMessage `json:"annotations,omitempty"`
	Pos         string                     `json:"-"` // the file:line that declares it, for errors
}

// MarshalJSON encodes f without a position: the embedded loadjson.Field's Pos
// is left out, whoever built f. As the Graph's encoders do not escape HTML,
// neither does it; json.Marshal of the Graph escapes the result anyway.
func (f Field) MarshalJSON() ([]byte, error) {
	type plain Field // without this method
	p := plain(f)
	p.Field.Pos = ""
	// What names the functions is the loader's, for Lower, and not part of
	// the plugin model.
	p.DefaultRef, p.UpdateDefaultRef, p.ValidatorRefs = nil, nil, nil
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(p); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// Rel is the relation an edge stands for, and where it is stored.
type Rel struct {
	Kind    string   `json:"kind"`    // "O2O", "O2M", "M2O", "M2M"
	Table   string   `json:"table"`   // the table holding the foreign key, or the join table or edge schema's table
	Columns []string `json:"columns"` // the foreign key; for M2M the owner's and the target's columns of that table
	// EdgeSchema names, on M2M, the edge schema whose table holds the links
	// instead of a join table.
	EdgeSchema string `json:"edge_schema,omitempty"`
	OnDelete   string `json:"on_delete,omitempty"` // the foreign key's action: "CASCADE", "SET NULL", "RESTRICT", "NO ACTION", or "" for a NOT NULL key that sets none (NO ACTION). Recorded for the migration planner, not in the plugin model
}

// Index is an index of an entity's table.
type Index struct {
	Name        string                     `json:"name"`
	Derived     bool                       `json:"derived,omitempty"` // Name is ent's, or prefixed with the table, uncapped: each dialect caps it with ddl.Symbol
	Columns     []string                   `json:"columns"`
	Unique      bool                       `json:"unique,omitempty"`
	Where       string                     `json:"where,omitempty"`
	Method      string                     `json:"method,omitempty"`   // the PostgreSQL access method in lower case; "" for btree
	Desc        []string                   `json:"desc,omitempty"`     // the columns that sort descending
	OpClass     map[string]string          `json:"op_class,omitempty"` // a column's operator class
	Annotations map[string]json.RawMessage `json:"annotations,omitempty"`
	Pos         string                     `json:"-"` // the file:line that declares the index, for errors
}

// Error is one rule a schema breaks, or one misuse of the DSL. Build joins
// every Error it finds; Load, every misuse.
type Error struct {
	Pos    string // the file:line of the element, or ""
	Schema string // the schema type's name; "" for no schema
	Where  string // `field "name"`, `edge "posts"`, `index 0`, or ""
	Reason string
}

// Error returns `<pos>: schema User: field "name": reason`. The position is
// left out when Pos is "", the schema when Schema is "", and the element when
// Where is "".
func (e *Error) Error() string {
	var b strings.Builder
	if e.Pos != "" {
		b.WriteString(e.Pos + ": ")
	}
	if e.Schema != "" {
		b.WriteString("schema " + e.Schema + ": ")
	}
	if e.Where != "" {
		b.WriteString(e.Where + ": ")
	}
	b.WriteString(e.Reason)
	return b.String()
}

// Entity returns the entity named name, or nil.
func (g *Graph) Entity(name string) *Entity {
	for _, e := range g.Entities {
		if e.Name == name {
			return e
		}
	}
	return nil
}

// Field returns the entity's first field named name, or nil.
func (e *Entity) Field(name string) *Field {
	for _, f := range e.Fields {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// Edge returns the entity's first edge named name, or nil.
func (e *Entity) Edge(name string) *Edge {
	for _, ed := range e.Edges {
		if ed.Name == name {
			return ed
		}
	}
	return nil
}
