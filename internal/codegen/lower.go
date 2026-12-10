package codegen

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/syssam/velox/plugin"
)

// reserved are the Go names of the methods an entity has, which no field or
// edge may take.
var reserved = map[string]bool{"VeloxMeta": true, "VeloxKey": true, "String": true, "GoString": true, "Policy": true, "Hooks": true, "Interceptors": true}

// Lower maps g to the model Render writes: Go names and types, handle kinds,
// enums, the join entities of many-to-many relations, and the code of
// defaults and checks. It returns every rule the output would break
// (a name taken twice, an import name clash), as *Error values joined with
// errors.Join, ordered by schema name.
//
// Lower does not change g. Two calls with equal Graphs and Configs give equal
// results.
func Lower(g *Graph, cfg Config) (*Out, error) {
	l := &lowerer{
		g: g, cfg: cfg,
		out: &Out{Package: cmp.Or(cfg.Package, "veloxgen"), SchemaPath: cmp.Or(cfg.SchemaPath, g.Package), UserDoc: cfg.UserDoc,
			GenPath: cfg.GenPath},
		joins: map[string]*join{},
	}
	l.owned = map[string]string{
		"velox": "github.com/syssam/velox", "errors": "errors", "fmt": "fmt",
		"regexp": "regexp", "time": "time", "json": "encoding/json", "utf8": "unicode/utf8",
	}
	l.schemaNames()
	l.entities()
	l.relations()
	l.finish()
	for _, ge := range l.g.Entities {
		if l.schemaValue(ge) {
			l.out.NeedsSch = true
			l.out.EntityTable = true
		}
	}
	if l.out.EntityTable {
		l.entityTables()
	}
	if len(l.errs) > 0 {
		slices.SortStableFunc(l.errs, func(x, y *Error) int { return strings.Compare(x.Schema, y.Schema) })
		errs := make([]error, len(l.errs))
		for i, e := range l.errs {
			errs[i] = e
		}
		return nil, errors.Join(errs...)
	}
	for _, e := range l.out.Entities {
		if e.Bidi && e.Bound.PolicyConds != "" {
			return nil, bidiPolicyError(e)
		}
		l.out.Privacy = l.out.Privacy || e.Bound.Privacy
	}
	return l.out, nil
}

// entityTables sets each entity's Entities and Table: the package's table
// of every entity when Config.Tables is nil or Open, else the entity's own
// table of the entities Config.Tables says it needs, or none (ADR 0199).
func (l *lowerer) entityTables() {
	t := l.cfg.Tables
	for _, e := range l.out.Entities {
		if t == nil || t.Open != "" {
			e.Entities = entityTableFunc
			continue
		}
		need := t.Need[e.Name]
		if len(need) == 0 {
			continue
		}
		for _, x := range l.out.Entities {
			if slices.Contains(need, x.Name) {
				e.OwnTable = append(e.OwnTable, x)
			}
		}
		e.Entities = camel(e.Label) + "EntityTable"
	}
}

// entityTableFunc is the function of the package's table of every entity.
const entityTableFunc = "veloxEntityTable"

// behaviourKinds are the kinds of an entity's behaviour.
var behaviourKinds = []string{"Policy", "Hooks", "Interceptors"}

// schemaNames picks the names the generated code gives the schema package
// and velox's schema package: their own, schema for velox's, unless a name
// is taken, by the generated code or a field type's package. Then the
// schema package is userschema, and velox's is veloxschema.
func (l *lowerer) schemaNames() {
	taken := maps.Clone(l.owned)
	taken[l.out.Package] = ""
	for _, e := range l.g.Entities {
		for _, f := range e.Fields {
			if f.GoType != nil {
				for _, p := range importNames(f.GoType) {
					if _, ok := taken[p.name]; !ok {
						taken[p.name] = p.path
					}
				}
			}
		}
	}
	free := func(n, p string) bool {
		old, ok := taken[n]
		return !ok || old == p
	}
	pick := func(want, alt, p string) string {
		n := want
		for i := 1; !free(n, p); i++ {
			n = alt
			if i > 1 {
				n = alt + strconv.Itoa(i)
			}
		}
		taken[n] = p
		l.owned[n] = p
		return n
	}
	l.out.SchemaName = pick(cmp.Or(l.cfg.SchemaName, guessName(l.out.SchemaPath)), "userschema", l.out.SchemaPath)
	l.vschema = pick("schema", "veloxschema", schemaPkg)
}

// schemaValue sets the Schema of ge's entity, the value its Descriptor names
// for velox to read its behaviour from, when the schema or a mixin it lists
// declares a Policy, Hooks or Interceptors method, or an edge.Via with
// Where conditions, which velox reads from it too. It is a pointer when the
// schema implements schema.Interface through one. It reports whether it
// set it, which the file reads from the schema package.
func (l *lowerer) schemaValue(ge *Entity) bool {
	s := l.state[ge.Name]
	if s == nil {
		return false
	}
	e := s.out
	b := e.Bound
	where := slices.ContainsFunc(ge.Vias, func(v *Via) bool { return v.Where > 0 })
	if !b.Policy && !b.Hooks && !b.Interceptors && len(l.cfg.Mixins[ge.Name]) == 0 && !where {
		return false
	}
	e.Schema = l.out.SchemaName + "." + e.Name + "{}"
	if ge.Pointer {
		e.Schema = "&" + e.Schema
	}
	e.NeedsSch = true
	return true
}

// bidiPolicyError is the *FileError of the Policy of e, the join entity of a
// bidirectional edge, that sets Read, Write, Query or Mutation where
// Bound.PolicyConds says.
func bidiPolicyError(e *OutEntity) error {
	at := e.Bound.PolicyConds
	i := strings.LastIndexByte(at, ':')
	line, _ := strconv.Atoi(at[i+1:])
	return &FileError{Path: at[:i], Line: line, Reason: e.Name + ".Policy sets Read, Write, Query or Mutation: the join entity of a bidirectional edge allows only Insert, " +
		"as a condition would show or delete one row of a link"}
}

// lowerer holds the state of one Lower.
type lowerer struct {
	g     *Graph
	cfg   Config
	out   *Out
	errs  []*Error
	state map[string]*entState // by entity name
	joins map[string]*join     // by join table
	owned map[string]string    // the package names the generated code uses, with their paths
	enums []*enumDecl
	// enumChecks are the validators of the enum fields' Go types, by
	// enumCheckKey, and checkList the same in the order of their first
	// field.
	enumChecks map[string]*enumCheck
	checkList  []*enumCheck
	// vschema is the name the generated code gives velox's schema package.
	vschema string
}

// join is a join entity with the edge that made it.
type join struct {
	ent   *OutEntity
	st    *entState
	owner string // the schema of the edge
	at    loc    // the edge
}

// enumDecl is a generated enum type with the field that declares it.
type enumDecl struct {
	enum   *OutEnum
	schema string
	at     loc             // the field
	users  map[string]bool // the entities with a field of the type
}

// enumCheck is the validator of an enum field's Go type, which every Check
// of a field of the type calls, with the entities that call it.
type enumCheck struct {
	check  *OutCheck
	schema string
	at     loc // the first field
	users  map[string]bool
	paths  []string // the import paths of the Go type
}

// entState is the state of lowering one entity.
type entState struct {
	l       *lowerer
	name    string // the schema or join entity's name, for errors
	pos     string // the line of an error whose element has none: the schema's, or the edge's of a join entity
	out     *OutEntity
	paths   map[string]string // import name → path
	sch     bool              // the code reads the schema package
	regexps int
	reads   int               // values read from descriptors into setup
	descs   map[string]string // a field's name → the expression of its descriptor, fds[i]
	names   []string          // the quoted names FieldDescriptors reads, in the order of fds
	descsOf string            // the schema value FieldDescriptors reads them from
	setup   []string
	cases   []string
}

// fail records an error of the element at, at its line or else s.pos.
func (s *entState) fail(at loc, format string, args ...any) {
	s.l.errs = append(s.l.errs, &Error{Pos: cmp.Or(at.pos, s.pos), Schema: s.name, Where: at.where, Reason: fmt.Sprintf(format, args...)})
}

// use adds the import path p, which the code refers to as name. Two paths with
// one name are an error.
func (s *entState) use(p, name string, at loc) {
	if owner, ok := s.l.owned[name]; ok && owner != p {
		s.fail(at, "imports %s, but the generated code uses the name %s for %s", p, name, owner)
		return
	}
	if old, ok := s.paths[name]; ok && old != p {
		s.fail(at, "imports %s and %s both named %s", old, p, name)
		return
	}
	s.paths[name] = p
}

// entities lowers the graph's entities (not their relations yet).
func (l *lowerer) entities() {
	l.state = make(map[string]*entState, len(l.g.Entities))
	for _, e := range l.g.Entities {
		s := &entState{l: l, name: e.Name, pos: e.Pos, paths: map[string]string{}}
		s.out = &OutEntity{
			Name: e.Name, Label: e.Label, Handles: plugin.GoPlural(e.Name), Table: e.Table, TableSchema: e.TableSchema,
			Bound: l.cfg.Bound[e.Name],
		}
		if raw, ok := e.Annotations["Comment"]; ok {
			var c struct {
				Text string `json:"text"`
			}
			if err := json.Unmarshal(raw, &c); err != nil {
				s.fail(loc{}, "its Comment annotation is not a comment: %v", err)
			}
			s.out.Comment = c.Text
		}
		for i, f := range e.Fields {
			if isDeclared(f) {
				s.exported(f)
			}
			s.out.Fields = append(s.out.Fields, s.field(e, i, f))
		}
		s.out.PrimaryKey = []int{0}
		for i, ix := range e.Indexes {
			oi := OutIndex{Columns: []int{}, Unique: ix.Unique && ix.Where == ""} // a partial index is not unique for the table
			for _, c := range ix.Columns {
				if j := columnIndex(e, c); j >= 0 {
					oi.Columns = append(oi.Columns, j)
				} else {
					s.fail(indexLoc(i, e.Indexes[i]), "column %q is not a field's", c)
				}
			}
			s.out.Indexes = append(s.out.Indexes, oi)
		}
		// A field's Unique is a single-column unique index, after the
		// declared ones, which the runtime's uniqueness rules read. The ID is
		// unique by being the primary key. A declared full unique index on the
		// field alone already is that index, and is not repeated.
		for i, f := range e.Fields {
			if !f.Unique || i == 0 {
				continue
			}
			ix := OutIndex{Columns: []int{i}, Unique: true}
			if !slices.ContainsFunc(s.out.Indexes, func(d OutIndex) bool { return d.Unique && slices.Equal(d.Columns, ix.Columns) }) {
				s.out.Indexes = append(s.out.Indexes, ix)
			}
		}
		l.state[e.Name] = s
		l.out.Entities = append(l.out.Entities, s.out)
	}
}

// exported refuses a GoType of f that names an unexported type, such as
// schema.cents or the element of []*other.point, with f's position. The
// generated code refers to a GoType by its Ident, through an import of its
// package, so each name in it must be exported. (A type of the generated
// package itself cannot be a GoType: the schema package, which the
// generated code imports, would import it back.)
func (s *entState) exported(f *Field) {
	if f.GoType == nil {
		return
	}
	if q := unexportedName(f.GoType.Ident); q != "" {
		s.l.errs = append(s.l.errs, &Error{Pos: f.Pos, Schema: s.name, Where: fieldAt(f.Name),
			Reason: fmt.Sprintf("its Go type %s names %s, which is unexported: the generated package cannot refer to it; export it", f.GoType.Ident, q)})
	}
}

// unexportedName is the first qualified name in the type expression ident,
// such as "schema.cents" in "[]*schema.cents", whose name is unexported, or "".
func unexportedName(ident string) string {
	x, err := parser.ParseExpr(ident)
	if err != nil {
		return ""
	}
	var q string
	ast.Inspect(x, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok && q == "" && !ast.IsExported(s.Sel.Name) {
			if pkg, ok := s.X.(*ast.Ident); ok {
				q = pkg.Name + "." + s.Sel.Name
			}
		}
		return q == ""
	})
	return q
}

func columnIndex(e *Entity, column string) int {
	return slices.IndexFunc(e.Fields, func(f *Field) bool { return f.Column == column })
}

// colConst is the name of the constant for column i of o, which renderEntity
// declares: the position the handles, the descriptor and Check share.
func colConst(o *OutEntity, i int) string {
	if i < 0 || i >= len(o.Fields) {
		return strconv.Itoa(i) // reported as an error elsewhere; the code is not written
	}
	return camel(o.Label) + "Col" + o.Fields[i].GoName
}

// edgeConst is the name of the constant for edge i of o.
func edgeConst(o *OutEntity, i int) string {
	return camel(o.Label) + "Edge" + o.Rels[i].GoName
}

func fieldIndex(e *Entity, name string) int {
	return slices.IndexFunc(e.Fields, func(f *Field) bool { return f.Name == name })
}

// finish completes the entities' files, adds the join entities, and checks
// that the generated names are distinct.
func (l *lowerer) finish() {
	l.placeChecks()
	for _, e := range l.g.Entities {
		l.complete(l.state[e.Name])
	}
	joins := make([]*join, 0, len(l.joins))
	for _, j := range l.joins {
		joins = append(joins, j)
	}
	slices.SortFunc(joins, func(a, b *join) int { return cmp.Compare(a.ent.Name, b.ent.Name) })
	for _, j := range joins {
		l.complete(j.st)
		l.out.Entities = append(l.out.Entities, j.ent)
	}
	slices.SortFunc(l.enums, func(a, b *enumDecl) int { return cmp.Compare(a.enum.Type, b.enum.Type) })
	for _, d := range l.enums {
		if len(d.users) == 1 {
			// One entity has fields of it: its file declares it.
			d.enum.Owner = d.schema
		}
		l.out.Enums = append(l.out.Enums, d.enum)
	}
	l.checkDeclared(joins)
	l.checkJoinTables(joins)
	l.checkLabels()
}

// placeChecks gives each enum validator to the file that declares it: the
// file of the one entity whose Check calls it, which then imports errors,
// or else velox.go, which then imports errors and the Go type's packages.
func (l *lowerer) placeChecks() {
	slices.SortFunc(l.checkList, func(a, b *enumCheck) int { return cmp.Compare(a.check.Func, b.check.Func) })
	for _, c := range l.checkList {
		if len(c.users) == 1 {
			s := l.state[c.schema]
			s.out.Checks = append(s.out.Checks, c.check)
			s.useStd("errors", c.at)
			continue
		}
		l.out.Checks = append(l.out.Checks, c.check)
		l.out.Imports = append(l.out.Imports, c.paths...)
	}
	if len(l.out.Checks) > 0 {
		l.out.Imports = append(l.out.Imports, "errors")
	}
	slices.Sort(l.out.Imports)
	l.out.Imports = slices.Compact(l.out.Imports)
}

// complete writes the check code, the imports and NeedsSch of an entity.
func (l *lowerer) complete(s *entState) {
	o := s.out
	o.CheckCode = strings.TrimRight(strings.Join(s.cases, ""), "\n")
	o.CheckCases = len(s.cases)
	if len(s.names) > 0 {
		read := fmt.Sprintf("fds := %s.FieldDescriptors(%s, %s)", s.l.vschema, s.descsOf, strings.Join(s.names, ", "))
		s.setup = append([]string{read}, s.setup...)
	}
	o.CheckSetup = strings.Join(s.setup, "\n")
	for _, p := range s.paths {
		o.Imports = append(o.Imports, p)
	}
	slices.Sort(o.Imports)
	if _, ok := s.paths[s.l.vschema]; ok && s.l.vschema != "schema" {
		o.ImportAs = map[string]string{schemaPkg: s.l.vschema}
	}
	o.NeedsSch = s.sch
	l.out.NeedsSch = l.out.NeedsSch || s.sch
}
