package veloxvet

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// Handles reports misuse of the handles velox-gen writes that compiles
// and fails, or misleads, at run time: an edge setter that velox refuses
// for its edge, and a write to a handle variable.
var Handles = &analysis.Analyzer{
	Name:      "handles",
	Doc:       handlesDoc,
	URL:       "https://pkg.go.dev/github.com/syssam/velox/veloxvet#Handles",
	Run:       runHandles,
	FactTypes: []analysis.Fact{(*handleVar)(nil)},
}

const handlesDoc = `report an edge setter velox refuses, and a write to a handle variable

Every relation handle is a velox.Rel, so each has Set, Add, Remove and
Clear, and the statement that holds one velox refuses fails at run time.
The check reports, with velox's own error, the calls refused for the
edge's kind:

  - every setter of an edge.Via edge, recursive or not, which is
    read-only: veloxgen.Environments.Descendants.Add(id);
  - Set of a many-to-many edge, or of an edge whose foreign key the
    target holds: veloxgen.Users.Posts.Set(id);
  - Add, Remove and Clear of an edge whose foreign key is on the owner's
    row, or of a bidirectional one-to-one edge, and of an edge whose key
    on the target is not nullable: veloxgen.Posts.Author.Add(id);
  - Add of keys through an edge schema with a column Add cannot fill;
  - Remove of keys, and Clear, of an edge whose key on the target is a
    Required edge's, which velox refuses to set NULL.

The edge's kind is read from the Descriptor velox-gen writes, while the
check runs on the generated package. A setter is checked when it is
called on a handle variable's field, as veloxgen.Posts.Tags, or on that
field's Where, OrderBy, LimitEach, MaxRows or With. One held in a
variable is not followed, and an edge whose kind the Descriptor does
not settle is not reported.

The check also reports an assignment, outside the generated package, to
a handle variable or to one of its fields, as veloxgen.Users = h or
veloxgen.Users.Age.I = 0: every statement that uses the handles reads
the variable, so the write changes them all.

A comment //velox:handle-ok on any line of the statement, or alone on
the line before it, waives the report: for a test that expects velox to
refuse the setter.`

// handleDirective waives a Handles report, as directive waives an
// Unbounded one.
const handleDirective = "//velox:handle-ok"

// handleVar is the fact of a generated package's variable of an entity's
// handles: the edge setters velox refuses, by the handle's field.
type handleVar struct {
	Edges []edgeRule
}

// edgeRule is the setters velox refuses for the relation of one field.
type edgeRule struct {
	Field   string
	Refused []refusal
}

// refusal is a setter velox refuses, and velox's error.
type refusal struct {
	Method string
	// Keys says the setter is refused only when it is given a key.
	Keys bool
	Err  string
}

// AFact marks handleVar as a go/analysis fact.
func (*handleVar) AFact() {}

// String names the fact in analysistest's expectations: the refused
// setters by field, as Field:Set,Add.
func (f *handleVar) String() string {
	var b strings.Builder
	b.WriteString("Handles(")
	for i, e := range f.Edges {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(e.Field + ":")
		for j, r := range e.Refused {
			if j > 0 {
				b.WriteByte(',')
			}
			b.WriteString(r.Method)
			if r.Keys {
				b.WriteString("+keys")
			}
		}
	}
	b.WriteByte(')')
	return b.String()
}

// refused returns the refusal of method on field, if any.
func (f *handleVar) refused(field, method string) (refusal, bool) {
	for _, e := range f.Edges {
		if e.Field != field {
			continue
		}
		for _, r := range e.Refused {
			if r.Method == method {
				return r, true
			}
		}
	}
	return refusal{}, false
}

// relKeeps are the methods of velox.Rel that return a Rel of the same
// edge, which an edge setter may follow.
var relKeeps = map[string]bool{"Where": true, "OrderBy": true, "LimitEach": true, "MaxRows": true, "With": true}

// relSetters are velox.Rel's edge setters.
var relSetters = []string{"Set", "Add", "Remove", "Clear"}

func runHandles(pass *analysis.Pass) (any, error) {
	if !reaches(pass.Pkg, veloxPath, map[*types.Package]bool{}) {
		return nil, nil
	}
	exportHandles(pass)
	h := &handlesChecker{pass: pass, ok: findDirectives(pass, handleDirective)}
	for _, f := range pass.Files {
		ast.Inspect(f, h.node)
	}
	return nil, nil
}

// entityDesc is what the check knows of an entity's Descriptor.
type entityDesc struct {
	name  string // the entity as velox names it, pkg.E
	pk    []int
	cols  []descCol
	edges []*edgeDesc // nil entries are edges the check cannot read
}

// descCol is a column of an entityDesc.
type descCol struct {
	field    string
	nullable int8   // 1 nullable, -1 not, 0 unknown
	required string // the Required edge whose key the column holds, or ""
}

// edgeKind is the function that made an edge's EdgeDescriptor.
type edgeKind uint8

const (
	edgeTo edgeKind = iota + 1
	edgeBidi
	edgeThrough
)

// edgeDesc is an edge of an entityDesc.
type edgeDesc struct {
	name                string
	kind                edgeKind
	via                 bool
	ownerCol, targetCol int
	target              *types.TypeName
	join                string // EdgeThrough's J, as velox names it
	unfilled            bool   // EdgeThrough has columns Add cannot fill
}

// exportHandles exports a handleVar fact for each package variable whose
// value is a composite literal of velox handles.
func exportHandles(pass *analysis.Pass) {
	descs := descriptors(pass)
	for _, f := range pass.Files {
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.VAR {
				continue
			}
			for _, s := range g.Specs {
				s := s.(*ast.ValueSpec)
				if len(s.Names) != len(s.Values) {
					continue
				}
				for i, name := range s.Names {
					v, ok := pass.TypesInfo.Defs[name].(*types.Var)
					if !ok || name.Name == "_" {
						continue
					}
					if fact := handlesOf(pass, descs, s.Values[i]); fact != nil {
						pass.ExportObjectFact(v, fact)
					}
				}
			}
		}
	}
}

// handlesOf is the fact of a variable whose value is x, or nil when x is
// not a literal of a struct of this package each of whose fields it gives
// is a velox handle's literal.
func handlesOf(pass *analysis.Pass, descs map[*types.TypeName]*entityDesc, x ast.Expr) *handleVar {
	lit, ok := x.(*ast.CompositeLit)
	if !ok {
		return nil
	}
	n, ok := types.Unalias(pass.TypesInfo.TypeOf(lit)).(*types.Named)
	if !ok || n.Obj().Pkg() != pass.Pkg {
		return nil
	}
	fs := fields(lit)
	if len(fs) == 0 {
		return nil
	}
	fact := &handleVar{}
	for _, f := range fs {
		val, _ := f.value.(*ast.CompositeLit)
		var h *types.Named
		if val != nil {
			h, _ = types.Unalias(pass.TypesInfo.TypeOf(val)).(*types.Named)
		}
		if h == nil || h.Obj().Pkg() == nil || h.Obj().Pkg().Path() != veloxPath {
			return nil
		}
		if h.Obj().Name() != "Rel" {
			continue
		}
		owner, _ := types.Unalias(h.TypeArgs().At(0)).(*types.Named)
		i, ok := constInt(pass.TypesInfo, field(fields(val), "I"))
		var d *entityDesc
		if owner != nil {
			d = descs[owner.Obj()]
		}
		if !ok || d == nil || i < 0 || i >= len(d.edges) {
			continue
		}
		if r := d.refusals(d.edges[i], descs); len(r) > 0 {
			fact.Edges = append(fact.Edges, edgeRule{Field: f.name, Refused: r})
		}
	}
	return fact
}

// litField is a field a struct literal gives.
type litField struct {
	name  string
	value ast.Expr
}

// fields are the fields lit, a literal of a struct or a slice, gives by
// name, in its order; nil when it gives them by position, or is empty.
func fields(lit *ast.CompositeLit) []litField {
	var out []litField
	for _, el := range lit.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			return nil
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			return nil
		}
		out = append(out, litField{key.Name, kv.Value})
	}
	return out
}

// field is the value fs give the field name, nil when none.
func field(fs []litField, name string) ast.Expr {
	for _, f := range fs {
		if f.name == name {
			return f.value
		}
	}
	return nil
}

// constInt is x's value when x is a constant int.
func constInt(info *types.Info, x ast.Expr) (int, bool) {
	v := info.Types[x].Value
	if v == nil || v.Kind() != constant.Int {
		return 0, false
	}
	i, ok := constant.Int64Val(v)
	return int(i), ok
}

// descriptors reads the package's velox.Descriptor literals, by entity.
// An entity with two literals, or one the check cannot read, has none. A
// literal in a test file counts only for an entity that the package's
// other files do not describe: a test's own Descriptor does not hide the
// package's from the test variant.
func descriptors(pass *analysis.Pass) map[*types.TypeName]*entityDesc {
	out := map[*types.TypeName]*entityDesc{}
	seen := map[*types.TypeName]bool{}
	var own map[*types.TypeName]bool
	for _, test := range []bool{false, true} {
		if test {
			own = maps.Clone(seen)
		}
		for _, f := range pass.Files {
			if strings.HasSuffix(pass.Fset.File(f.Pos()).Name(), "_test.go") != test {
				continue
			}
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.CompositeLit)
				if !ok {
					return true
				}
				e := descriptorEntity(pass.TypesInfo.TypeOf(lit))
				if e == nil || e.Obj().Pkg() != pass.Pkg {
					return true
				}
				switch {
				case own[e.Obj()]:
				case seen[e.Obj()]:
					delete(out, e.Obj())
				default:
					seen[e.Obj()] = true
					if d := readDescriptor(pass.TypesInfo, e, lit); d != nil {
						out[e.Obj()] = d
					}
				}
				return false
			})
		}
	}
	return out
}

// readDescriptor reads lit, a velox.Descriptor[e] literal, or returns nil
// when its key, columns or edges are not literals it can read.
func readDescriptor(info *types.Info, e *types.Named, lit *ast.CompositeLit) *entityDesc {
	d := &entityDesc{name: veloxName(e.Obj())}
	fs := fields(lit)
	elts := func(name string) ([]ast.Expr, bool) {
		x := field(fs, name)
		if x == nil {
			return nil, true
		}
		s, ok := x.(*ast.CompositeLit)
		if !ok {
			return nil, false
		}
		return s.Elts, true
	}
	pk, ok1 := elts("PrimaryKey")
	cols, ok2 := elts("Columns")
	edges, ok3 := elts("Edges")
	if !ok1 || !ok2 || !ok3 {
		return nil
	}
	for _, x := range pk {
		i, ok := constInt(info, x)
		if !ok {
			return nil
		}
		d.pk = append(d.pk, i)
	}
	for _, x := range cols {
		c, ok := readColumn(info, e, x)
		if !ok {
			return nil
		}
		d.cols = append(d.cols, c)
	}
	for _, x := range edges {
		d.edges = append(d.edges, readEdge(info, x))
	}
	return d
}

// veloxName is the entity as velox's errors name it: its reflect.Type's
// String.
func veloxName(t *types.TypeName) string { return t.Pkg().Name() + "." + t.Name() }

// readColumn reads x, a ColumnDescriptor literal of entity e: its field,
// its RequiredEdge and, when e has the field, whether the column is
// nullable, as velox decides: its field is a pointer, or the literal says
// Nullable.
func readColumn(info *types.Info, e *types.Named, x ast.Expr) (descCol, bool) {
	lit, ok := x.(*ast.CompositeLit)
	if !ok {
		return descCol{}, false
	}
	fs := fields(lit)
	name := info.Types[field(fs, "Field")].Value
	if name == nil {
		return descCol{}, false
	}
	nullable := false
	if x := field(fs, "Nullable"); x != nil {
		v := info.Types[x].Value
		if v == nil {
			return descCol{}, false
		}
		nullable = constant.BoolVal(v)
	}
	c := descCol{field: constant.StringVal(name)}
	if x := field(fs, "RequiredEdge"); x != nil {
		v := info.Types[x].Value
		if v == nil {
			return descCol{}, false
		}
		c.required = constant.StringVal(v)
	}
	if s, ok := e.Underlying().(*types.Struct); ok {
		for f := range s.Fields() {
			if f.Name() == c.field && !f.Embedded() {
				_, ptr := types.Unalias(f.Type()).Underlying().(*types.Pointer)
				c.nullable = -1
				if ptr || nullable {
					c.nullable = 1
				}
			}
		}
	}
	return c, true
}

// readEdge reads x, an EdgeDescriptor made by velox's EdgeTo, EdgeBidi,
// EdgeThrough, Via or RecursiveVia, or returns nil. Their arguments and
// type arguments are as velox declares them, or the package would not
// compile.
func readEdge(info *types.Info, x ast.Expr) *edgeDesc {
	call, ok := ast.Unparen(x).(*ast.CallExpr)
	if !ok {
		return nil
	}
	name, targs := veloxCall(info, call.Fun)
	switch name {
	case "Via", "RecursiveVia":
		e := readEdge(info, call.Args[0])
		if e != nil {
			e.via = true
		}
		return e
	case "EdgeTo":
		return edgeOf(info, edgeTo, call.Args[0], call.Args[1], call.Args[2], typeArg(targs, 0))
	case "EdgeBidi":
		return edgeOf(info, edgeBidi, call.Args[0], call.Args[1], call.Args[2], typeArg(targs, 0))
	case "EdgeThrough":
		e := edgeOf(info, edgeThrough, call.Args[0], call.Args[1], call.Args[4], typeArg(targs, 1))
		j := typeArg(targs, 0)
		if e == nil || j == nil || call.Ellipsis.IsValid() {
			return nil
		}
		e.join, e.unfilled = veloxName(j), len(call.Args) > 5
		return e
	}
	return nil
}

// typeArg is the named type of a package that targs holds at i, or nil:
// a type parameter, as a generic helper passes, is not one.
func typeArg(targs *types.TypeList, i int) *types.TypeName {
	if targs == nil || i >= targs.Len() {
		return nil
	}
	n, ok := types.Unalias(targs.At(i)).(*types.Named)
	if !ok || n.Obj().Pkg() == nil {
		return nil
	}
	return n.Obj()
}

// edgeOf is the edge of kind with the name, columns and target given, or
// nil when they are not constants or the target is not a named type.
func edgeOf(info *types.Info, kind edgeKind, name, owner, target ast.Expr, t *types.TypeName) *edgeDesc {
	v := info.Types[name].Value
	oc, ok1 := constInt(info, owner)
	tc, ok2 := constInt(info, target)
	if v == nil || !ok1 || !ok2 || t == nil {
		return nil
	}
	return &edgeDesc{name: constant.StringVal(v), kind: kind, ownerCol: oc, targetCol: tc, target: t}
}

// veloxCall is the name and type arguments of the velox function that fun
// calls, "" when it calls another.
func veloxCall(info *types.Info, fun ast.Expr) (string, *types.TypeList) {
	var id *ast.Ident
	switch f := typeparamsBase(fun).(type) {
	case *ast.Ident:
		id = f
	case *ast.SelectorExpr:
		id = f.Sel
	default:
		return "", nil
	}
	fn, ok := info.Uses[id].(*types.Func)
	if !ok || fn.Pkg() == nil || fn.Pkg().Path() != veloxPath {
		return "", nil
	}
	return fn.Name(), info.Instances[id].TypeArgs
}

// typeparamsBase is x without its parentheses and index expressions.
func typeparamsBase(x ast.Expr) ast.Expr {
	for {
		switch e := ast.Unparen(x).(type) {
		case *ast.IndexExpr:
			x = e.X
		case *ast.IndexListExpr:
			x = e.X
		default:
			return e
		}
	}
}

// refusals are the setters velox refuses for e, an edge of d, with its
// errors, as velox's internal/engine/edgeset.go and validate.go word
// them. A condition that needs the target's Descriptor counts only when
// the package holds it.
func (d *entityDesc) refusals(e *edgeDesc, descs map[*types.TypeName]*entityDesc) []refusal {
	if e == nil {
		return nil
	}
	prefix := fmt.Sprintf("velox: %s: edge %s: ", d.name, e.name)
	all := func(msg string) []refusal {
		var out []refusal
		for _, m := range relSetters {
			out = append(out, refusal{Method: m, Err: prefix + msg})
		}
		return out
	}
	if e.via {
		return all("it is a Via edge, derived from declared edges and read-only; write the edges it is derived from")
	}
	setMsg := prefix + fmt.Sprintf("Set applies to an edge whose key is on the %s row; link this one with Add, Remove and Clear", d.name)
	if e.kind == edgeThrough {
		out := []refusal{{Method: "Set", Err: setMsg}}
		if e.unfilled {
			out = append(out, refusal{Method: "Add", Keys: true, Err: prefix + fmt.Sprintf("Add cannot fill the columns of %s that have no default; insert %s rows", e.join, e.join)})
		}
		return out
	}
	if e.ownerCol < 0 || e.ownerCol >= len(d.cols) {
		return nil
	}
	ownKey := len(d.pk) == 1 && d.pk[0] == e.ownerCol
	t := descs[e.target]
	if t != nil && (e.targetCol < 0 || e.targetCol >= len(t.cols)) {
		t = nil
	}
	var out []refusal
	if ownKey || t != nil && (len(t.pk) != 1 || t.pk[0] != e.targetCol) {
		out = append(out, refusal{Method: "Set", Err: setMsg})
	}
	if msg := d.linkRefusal(e, ownKey, t); msg != "" {
		for _, m := range relSetters[1:] {
			out = append(out, refusal{Method: m, Err: prefix + msg})
		}
	} else if t != nil && t.cols[e.targetCol].required != "" {
		// Remove and Clear set the target's key NULL, which velox's
		// validation refuses for the key of a Required edge.
		c := t.cols[e.targetCol]
		msg := fmt.Sprintf("velox: %s: %s: missing required edge %q", t.name, c.field, t.name[strings.LastIndexByte(t.name, '.')+1:]+"."+c.required)
		out = append(out, refusal{Method: "Remove", Keys: true, Err: msg}, refusal{Method: "Clear", Err: msg})
	}
	return out
}

// linkRefusal is why velox refuses Add, Remove and Clear of e, an EdgeTo
// or EdgeBidi of d whose target's Descriptor is t (nil when unknown), or
// "" when it does not, or the check cannot tell.
func (d *entityDesc) linkRefusal(e *edgeDesc, ownKey bool, t *entityDesc) string {
	for _, b := range d.edges {
		if b != nil && !b.via && b.kind == edgeBidi && b.ownerCol == e.ownerCol {
			return fmt.Sprintf("a bidirectional one-to-one edge is set by Set, or its key's column handle, %s, not by Add, Remove or Clear", d.cols[e.ownerCol].field)
		}
	}
	if !ownKey || t != nil && (len(t.pk) != 1 || t.pk[0] == e.targetCol) {
		return fmt.Sprintf("its key is on the %s row, %s: set it with Set, or that column's handle, not Add, Remove or Clear", d.name, d.cols[e.ownerCol].field)
	}
	if t != nil && t.cols[e.targetCol].nullable < 0 {
		return fmt.Sprintf("its key %s.%s is not nullable, so a %s always has an owner: set that column instead", t.name, t.cols[e.targetCol].field, t.name)
	}
	return ""
}

// handlesChecker checks the uses of handles in one package.
type handlesChecker struct {
	pass *analysis.Pass
	ok   directives
}

// node checks n, for ast.Inspect.
func (h *handlesChecker) node(n ast.Node) bool {
	switch n := n.(type) {
	case *ast.CallExpr:
		h.call(n)
	case *ast.AssignStmt:
		if n.Tok != token.DEFINE {
			for _, x := range n.Lhs {
				h.write(x)
			}
		}
	case *ast.IncDecStmt:
		h.write(n.X)
	case *ast.RangeStmt:
		if n.Tok == token.ASSIGN {
			for _, x := range []ast.Expr{n.Key, n.Value} {
				if x != nil {
					h.write(x)
				}
			}
		}
	}
	return true
}

// call reports call when it is an edge setter velox refuses for its edge.
func (h *handlesChecker) call(call *ast.CallExpr) {
	method, recv := relMethod(h.pass.TypesInfo, call.Fun)
	if method == "" || relKeeps[method] {
		return
	}
	for {
		c, ok := ast.Unparen(recv).(*ast.CallExpr)
		if !ok {
			break
		}
		m, r := relMethod(h.pass.TypesInfo, c.Fun)
		if !relKeeps[m] {
			return
		}
		recv = r
	}
	sel, ok := ast.Unparen(recv).(*ast.SelectorExpr)
	if !ok {
		return
	}
	s := h.pass.TypesInfo.Selections[sel]
	if s == nil || s.Kind() != types.FieldVal || s.Indirect() || len(s.Index()) != 1 {
		return
	}
	v := packageVar(h.pass.TypesInfo, sel.X)
	var fact handleVar
	if v == nil || !h.pass.ImportObjectFact(v, &fact) {
		return
	}
	r, ok := fact.refused(sel.Sel.Name, method)
	if !ok || r.Keys && (len(call.Args) == 0 || call.Ellipsis.IsValid()) {
		return
	}
	if h.ok.waives(h.pass, call.Pos()) {
		return
	}
	h.pass.Reportf(call.Lparen, "%s fails at run time: %s", method, r.Err)
}

// relMethod is the name of the velox.Rel method that fun selects, and its
// receiver, or "" when fun selects none.
func relMethod(info *types.Info, fun ast.Expr) (string, ast.Expr) {
	sel, ok := typeparamsBase(fun).(*ast.SelectorExpr)
	if !ok {
		return "", nil
	}
	s := info.Selections[sel]
	if s == nil || s.Kind() != types.MethodVal {
		return "", nil
	}
	recv := s.Obj().(*types.Func).Signature().Recv()
	n, ok := types.Unalias(recv.Type()).(*types.Named)
	if !ok {
		return "", nil
	}
	o := n.Origin().Obj()
	if o.Pkg() == nil || o.Pkg().Path() != veloxPath || o.Name() != "Rel" {
		return "", nil
	}
	return sel.Sel.Name, sel.X
}

// packageVar is the package-level variable that x names, as v or pkg.v.
func packageVar(info *types.Info, x ast.Expr) *types.Var {
	var id *ast.Ident
	switch x := ast.Unparen(x).(type) {
	case *ast.Ident:
		id = x
	case *ast.SelectorExpr:
		pkg, ok := ast.Unparen(x.X).(*ast.Ident)
		if !ok {
			return nil
		}
		if _, ok := info.Uses[pkg].(*types.PkgName); !ok {
			return nil
		}
		id = x.Sel
	default:
		return nil
	}
	v, ok := info.Uses[id].(*types.Var)
	if !ok || v.Pkg() == nil || v.Pkg().Scope().Lookup(v.Name()) != v {
		return nil
	}
	return v
}

// write reports x, the target of an assignment, when it is a handle
// variable of another package or a field of one.
func (h *handlesChecker) write(x ast.Expr) {
	at := x
	for {
		sel, ok := ast.Unparen(x).(*ast.SelectorExpr)
		if !ok {
			break
		}
		s := h.pass.TypesInfo.Selections[sel]
		if s == nil {
			break // pkg.v
		}
		if s.Kind() != types.FieldVal || s.Indirect() {
			return
		}
		x = sel.X
	}
	v := packageVar(h.pass.TypesInfo, x)
	if v == nil || v.Pkg() == h.pass.Pkg || !h.pass.ImportObjectFact(v, new(handleVar)) {
		return
	}
	if h.ok.waives(h.pass, at.Pos()) {
		return
	}
	h.pass.Reportf(at.Pos(), "assignment to %s, velox-gen's handles of %s.%s: every statement that uses them reads the variable",
		types.ExprString(at), v.Pkg().Name(), v.Name())
}
