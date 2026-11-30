package sdl

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/syssam/velox/plugin"
)

// Render returns the SDL of m: the content of velox.graphql, without the
// generated-file header, which velox-gen adds.
//
// Each entity that is neither skipped nor a join entity becomes a type with
// its connection and edge types, its enums, and as its annotations ask, its
// order, its where input and its mutation inputs; the root Query has each
// entity's QueryField. It has no root Mutation: the
// application declares its mutations, which take the inputs, in its own
// schema. The output depends only on m: entities come in
// name order, fields and edges in the model's order.
//
// It fails, naming the schema and the element, on a model it cannot render:
// a field type with no GraphQL type, a name that is not a GraphQL name, two
// elements that would declare one name, a type with no field to show, a
// directive from graphql.Directives that GraphQL does not allow where it is,
// or an annotation on an element it does not apply to.
//
// The application declares its own directives in its own schema files, so
// the SDL is validated without them: it is rendered again with only the
// directives GraphQL defines and @goField, and that SDL must be valid on its
// own.
//
// The application declares the types graphql.Type names on fields too, and
// velox validates the SDL with a scalar standing for each it does not
// declare itself.
func Render(m *plugin.Model) (string, error) { return RenderConfig(m, Config{}) }

// RenderConfig is Render under the options cfg. Under Config.PerEntity it
// is the files of RenderFiles one after another.
func RenderConfig(m *plugin.Model, cfg Config) (string, error) {
	files, _, err := RenderFiles(m, cfg)
	if err != nil {
		return "", err
	}
	return joinFiles(files), nil
}

// RenderFiles is RenderSurface with the SDL as its files: velox.graphql
// alone, or under Config.PerEntity velox.graphql first and then each
// entity's file, in name order (ADR 0125).
func RenderFiles(m *plugin.Model, cfg Config) ([]plugin.File, *Surface, error) {
	g, err := build(m, cfg)
	if err != nil {
		return nil, nil, err
	}
	s := g.surface()
	files, err := g.render(cfg)
	if err != nil {
		return nil, nil, err
	}
	return files, s, nil
}

// joinFiles is the content of files, one after another.
func joinFiles(files []plugin.File) string {
	var b strings.Builder
	for _, f := range files {
		b.WriteString(f.Content)
	}
	return b.String()
}

// render is the SDL of g, checked as RenderConfig says.
func (g *graph) render(cfg Config) ([]plugin.File, error) {
	e, err := g.plan(cfg)
	if err != nil {
		return nil, err
	}
	g.emit = e
	w := writer{app: true, cfg: cfg, emit: e}
	if cfg.PerEntity {
		w.parts = map[string]*strings.Builder{}
	}
	g.write(&w)
	out := w.String()
	if err := parse(out); err != nil {
		return nil, fmt.Errorf("velox-graphql wrote an SDL that does not parse, which is a bug: %w", err)
	}
	own := writer{cfg: cfg, emit: e}
	g.write(&own)
	// The application declares the types graphql.Type names that velox does
	// not, as it declares its directives, and the scalars of the vocabulary
	// apptypes= lists: a scalar stands for each.
	stubs := map[string]bool{}
	for _, t := range g.appScalars() {
		stubs[t] = true
	}
	for t := range g.appSet {
		if g.types.declared[t] == "" {
			stubs[t] = true
		}
	}
	for _, t := range slices.Sorted(maps.Keys(stubs)) {
		own.line("scalar ", t)
	}
	if _, err := Check(own.String()); err != nil {
		return nil, own.explain(err)
	}
	return w.files(), nil
}

// jsonList is the scalar of the elements of a JSON field of these Go types,
// which is a list of them, as entgql gives field.Strings: gqlgen binds the Go
// slice. A JSON field of any other Go type is JSON.
var jsonList = map[string]string{"[]string": "String", "[]int": "Int", "[]int64": "Int", "[]float64": "Float", "[]bool": "Boolean"}

// ---- writing ----

// writer writes the SDL, and remembers which element each line belongs to,
// so that an error gqlparser finds names the element.
type writer struct {
	strings.Builder
	app   bool     // write the application's directives too
	cfg   Config   // the options: under GraphQLGo, @goModel on every type
	at    string   // the element being written, "" for velox-graphql's own
	where []string // the element of each line written so far
	emit  *emit    // what is written, and where; nil for all of it, to one file
	// Under Config.PerEntity, the file being written, each file's lines,
	// and the files in the order first written.
	file      string
	parts     map[string]*strings.Builder
	fileOrder []string
}

func (w *writer) line(parts ...string) {
	for _, p := range parts {
		w.WriteString(p)
	}
	w.WriteByte('\n')
	w.where = append(w.where, w.at)
	if w.parts == nil {
		return
	}
	b := w.parts[w.file]
	if b == nil {
		b = &strings.Builder{}
		w.parts[w.file] = b
		w.fileOrder = append(w.fileOrder, w.file)
	}
	for _, p := range parts {
		b.WriteString(p)
	}
	b.WriteByte('\n')
}

// model is the @goModel directive, after a space, that binds a type to the
// Go type goType ("time.Time") under Config.GraphQLGo; "" otherwise.
func (w *writer) model(goType string) string {
	if !w.cfg.GraphQLGo {
		return ""
	}
	return " @goModel(model: " + quote(goType) + ")"
}

// gen is model of the Go type name in the generated package: velox-gen's
// or velox-graphql's, and not an alias, as gqlc compares a binding's Go
// types by name.
func (w *writer) gen(name string) string { return w.model(w.cfg.Package + "." + name) }

// vocabularyModels are the Go types velox's own types bind to under
// Config.GraphQLGo: each scalar the Go type entities hold, which gqlc then
// binds a field of to its struct field, and PageInfo and OrderDirection
// veloxgql's.
var vocabularyModels = map[string]string{
	"scalar Time":         "time.Time",
	"scalar UUID":         "github.com/google/uuid.UUID",
	"scalar Bytes":        "[]byte",
	"scalar JSON":         veloxgqlPath + ".JSON",
	"scalar Uint64":       "uint64",
	"scalar Cursor":       veloxgqlPath + ".Cursor",
	"type PageInfo":       veloxgqlPath + ".PageInfo",
	"enum OrderDirection": veloxgqlPath + ".OrderDirection",
}

// vocabularyLine is l, a line of the vocabulary, with its @goModel under
// Config.GraphQLGo.
func (w *writer) vocabularyLine(l string) string {
	head, brace := strings.CutSuffix(l, " {")
	goType, ok := vocabularyModels[head]
	if !ok || !w.cfg.GraphQLGo {
		return l
	}
	if l = head + w.model(goType); brace {
		l += " {"
	}
	return l
}

// prelude are the directives GraphQL defines, which gqlparser declares; any
// other directive of graphql.Directives the application declares.
var prelude = map[string]bool{"deprecated": true, "include": true, "skip": true, "specifiedBy": true, "defer": true, "oneOf": true}

// dirs renders ds, each after a space, leaving out the application's own
// directives unless w.app.
func (w *writer) dirs(ds []directive) string {
	var b strings.Builder
	for _, d := range ds {
		if w.app || d.name == "goField" || prelude[d.name] {
			b.WriteString(" " + d.text)
		}
	}
	return b.String()
}

// explain is err, an error gqlparser found in what w wrote, with the element
// of the line it is on.
func (w *writer) explain(err error) error {
	if ge, ok := errors.AsType[*gqlerror.Error](err); ok && len(ge.Locations) > 0 {
		if l := ge.Locations[0].Line; l >= 1 && l <= len(w.where) && w.where[l-1] != "" {
			return fmt.Errorf("%s: not valid GraphQL: %s", w.where[l-1], ge.Message)
		}
	}
	return fmt.Errorf("velox-graphql wrote an SDL that is not valid GraphQL, which is a bug: %w", err)
}

// desc writes text as a description, at indent.
func (w *writer) desc(indent, text string) {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	text = strings.ReplaceAll(text, `"""`, `\"""`)
	// One line, unless a closing """ would follow a quote or a backslash.
	if !strings.Contains(text, "\n") && !strings.HasSuffix(text, `"`) && !strings.HasSuffix(text, `\`) {
		w.line(indent, `"""`, text, `"""`)
		return
	}
	w.line(indent, `"""`)
	for l := range strings.SplitSeq(text, "\n") {
		if l = strings.TrimRight(l, " \t"); l == "" {
			w.line()
		} else {
			w.line(indent, l)
		}
	}
	w.line(indent, `"""`)
}

func (w *writer) field(f gqlField) {
	if f.resolver && !w.app {
		return // its type may be the application's own: the standalone check cannot see it
	}
	if !w.emit.keeps(f) {
		return // it names an entity's type that entities= leaves out, or an application's that apptypes= does not list
	}
	at := w.at
	w.at = f.where
	w.desc("  ", f.desc)
	w.line("  ", f.name, f.args, ": ", f.typ, f.def, w.dirs(f.dirs))
	w.at = at
}

const vocabulary = `# The vocabulary of velox's GraphQL types: the scalars, PageInfo and
# OrderDirection, bound to Go by contrib/graphql/veloxgql, and gqlgen's @goField
# and @goModel, as gqlgen documents them.

"""A time, as an RFC 3339 string."""
scalar Time

"""A UUID, as a string."""
scalar UUID

"""Bytes, as a base64 string."""
scalar Bytes

"""A JSON value."""
scalar JSON

"""An unsigned 64-bit integer, as a decimal string."""
scalar Uint64

"""An opaque cursor for paging through a connection."""
scalar Cursor

directive @goField(forceResolver: Boolean, name: String, omittable: Boolean, type: String, maxList: Int, batched: Boolean) on INPUT_FIELD_DEFINITION | FIELD_DEFINITION

directive @goModel(model: String, models: [String!], forceGenerate: Boolean) on OBJECT | INPUT_OBJECT | SCALAR | ENUM | INTERFACE | UNION

"""Information about a page of a connection."""
type PageInfo {
  """Whether there are more nodes after this page."""
  hasNextPage: Boolean!
  """Whether there are more nodes before this page."""
  hasPreviousPage: Boolean!
  """The cursor of the first node of the page."""
  startCursor: Cursor
  """The cursor of the last node of the page."""
  endCursor: Cursor
}

"""The direction of an order."""
enum OrderDirection {
  ASC
  DESC
}
`

// vocabularyScalars are the scalars of the vocabulary the application may
// declare itself, listing them in apptypes=. Cursor is velox's own.
var vocabularyScalars = []string{"Time", "UUID", "Bytes", "JSON", "Uint64"}

// appScalars are the scalars of the vocabulary that apptypes= lists, which
// velox.graphql leaves to the application.
func (g *graph) appScalars() []string {
	var s []string
	for _, t := range vocabularyScalars {
		if slices.Contains(g.cfg.AppTypes, t) {
			s = append(s, t)
		}
	}
	return s
}

func (g *graph) write(w *writer) {
	w.file = sharedFile
	leave := g.appScalars()
	for block := range strings.SplitSeq(strings.TrimSuffix(vocabulary, "\n"), "\n\n") {
		if slices.ContainsFunc(leave, func(s string) bool { return strings.HasSuffix(block, "\nscalar "+s) }) {
			continue
		}
		if !strings.HasPrefix(block, "#") {
			w.line()
		}
		for l := range strings.SplitSeq(block, "\n") {
			w.line(w.vocabularyLine(l))
		}
	}
	g.writeNode(w)

	// The root query holds the QueryFields; with none, the application
	// declares Query itself, as GraphQL has no empty type.
	if query := g.rootQuery(); len(query) > 0 {
		w.line()
		w.line("# The root query.")
		w.line()
		w.line("type Query {")
		for _, f := range query {
			w.field(f)
		}
		w.line("}")
	}
	g.writeSharedEnums(w)

	for _, o := range g.objects {
		if !g.emit.writesType(o) && !g.emit.partial(o) {
			continue
		}
		w.file = g.emit.file(o)
		g.writeObject(w, o)
	}
	w.file = sharedFile

	if binds := g.types.introspectionBinds(); binds != "" && !g.cfg.GraphQLGo {
		w.line()
		w.line("# GraphQL's own types keep gqlgen's models: the generated package has a Go")
		w.line("# type of each of these names, which gqlgen's autobind would bind instead.")
		w.line()
		for l := range strings.SplitSeq(strings.TrimSuffix(binds, "\n"), "\n") {
			w.line(l)
		}
	}
}

func (g *graph) writeObject(w *writer, o *object) {
	full := g.emit.writesType(o)
	w.line()
	switch {
	case !full:
		w.line("# ", o.ent.Name, ": only the inputs another written input names")
	case o.name == o.ent.Name:
		w.line("# ", o.ent.Name)
	default:
		w.line("# ", o.ent.Name, ", as the type ", o.name)
	}
	if full {
		w.line()
		w.at = "schema " + o.ent.Name
		w.desc("", o.ent.Comment)
		// The entity's own Go type, and not the alias of graphql.Type's name,
		// which gqlc does not see through.
		w.line("type "+o.name+g.implementsNode(o), w.gen(o.ent.Name), w.dirs(o.dirs), " {")
		for _, f := range o.fields {
			w.field(f)
		}
		w.line("}")
		w.at = ""
	}

	for _, en := range o.enums {
		if g.emit.writesEnumAt(o, en) {
			w.enum(en) // not a String, nor declared elsewhere
		}
	}

	if o.conn && full {
		writeConnection(w, o)
	}
	if o.order != nil && g.emit.writes(o, o.name+"Order") {
		w.order(o)
	}
	at := "schema " + o.ent.Name
	if o.hasWhere && g.emit.writes(o, o.name+"WhereInput") {
		w.at = at
		w.input("Filters "+o.name+" nodes: a node matches when every predicate given holds.", o.name+"WhereInput", o.where)
	}
	if o.create != nil && g.emit.writes(o, "Create"+o.name+"Input") {
		w.at = at
		w.input(inputDesc(o, true), "Create"+o.name+"Input", o.create)
	}
	if o.update != nil && g.emit.writes(o, "Update"+o.name+"Input") {
		w.at = at
		w.input(inputDesc(o, false), "Update"+o.name+"Input", o.update)
	}
	w.at = ""
}

// enum writes the declaration of en.
func (w *writer) enum(en gqlEnum) {
	w.line()
	// @goModel is not one of w.dirs's: it is velox-graphql's own, and
	// binds the type whether or not the application's directives are
	// written.
	bind := w.gen(cmp.Or(en.goType, en.name)) // velox-gen's type, not an alias of it
	if en.model != "" {
		bind = " @goModel(model: " + quote(en.model) + ")"
	}
	w.line("enum ", en.name, bind, " {")
	for _, v := range en.values {
		w.line("  ", v)
	}
	w.line("}")
}

// writeSharedEnums writes the enums no one entity's block declares: under
// Config.PerEntity those two entities' elements name, and under
// Config.Entities those of an entity not written.
func (g *graph) writeSharedEnums(w *writer) {
	if g.emit == nil || len(g.emit.shared) == 0 {
		return
	}
	w.line()
	w.line("# The enums of more than one entity, or of an entity not written.")
	for _, en := range g.emit.shared {
		w.enum(en)
	}
}

// writeConnection writes XConnection and XEdge of o. The edges list and an
// edge's node are nullable, as entgql's are and the Relay spec allows, so
// that a node a policy hides nulls itself and not its page; the Go code
// never gives a nil.
func writeConnection(w *writer, o *object) {
	const edges, node = "!]", ""
	w.line()
	w.line(`"""A connection to a list of `, o.name, `."""`)
	w.line("type ", o.name, "Connection", w.gen(o.name+"Connection"), " {")
	w.line(`  """The edges of this page."""`)
	w.line("  edges: [", o.name, "Edge", edges)
	w.line(`  """Information about this page."""`)
	w.line("  pageInfo: PageInfo!")
	w.line(`  """The number of nodes in the whole connection, not only on this page."""`)
	w.line("  totalCount: Int!")
	w.line("}")
	w.line()
	w.line(`"""An edge in a connection to a list of `, o.name, `."""`)
	w.line("type ", o.name, "Edge", w.gen(o.name+"Edge"), " {")
	w.line(`  """The `, o.name, ` at the end of the edge."""`)
	w.line("  node: ", o.name, node)
	w.line(`  """The cursor of this edge, for paging."""`)
	w.line("  cursor: Cursor!")
	w.line("}")
}
