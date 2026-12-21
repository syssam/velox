package codegen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"go/importer"
	"go/token"
	"go/types"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// CheckBehaviour reads the behaviour each entity's schema declares: its own
// Policy, Hooks and Interceptors methods (bound, from SchemaMethods) and
// its mixins' (mixins, from MixinBehaviour). ctx stops its go list. It
// returns a warning for each column, relation or entity that behaviour
// names with a value velox-gen cannot read, which velox checks when the
// statement runs.
//
// It type-checks, with go/types, the schema package that pattern names and
// each package that declares a mixin with behaviour, from source, against
// the export data go list, run in the module that holds dir, writes for
// their imports. A call counts when a behaviour method reaches it: in its
// body, or, transitively, in a function, method or variable of the same
// package that the body names. It is checked against every entity whose
// method reaches it:
//
//   - velox.HasEdge(name) and HasEdgeWith(name, ...) name a relation of
//     the entity. The conditions of HasEdgeWith name the target's columns.
//   - velox.FieldInSelect(column, entity, key, ...), and FieldInSelectRaw
//     after its reason, names an entity of the package, by its name in the
//     schema or by its table, as velox finds it in the package's
//     EntityTable; its column and key are of one type, or an integer and a
//     text column, and its conditions name the entity's columns.
//   - velox.FieldEQ(name, v) and the other Field functions name a column.
//     The value fits the column: FieldEQ, FieldNEQ, FieldGT, FieldGTE,
//     FieldLT and FieldLTE's, and each of FieldIn and FieldNotIn's.
//     FieldContains, FieldHasPrefix, FieldHasSuffix, FieldEqualFold and FieldContainsFold need
//     a text column; FieldIsNull and FieldNotNull a nullable one.
//   - A *velox.Mutation's Set, Fill, Value and Cleared, a velox.Row's
//     Value, IsZero and Set, and each name of velox.HasColumns and
//     HasCleared, name a column of the entity; a Set or Fill value fits
//     it.
//
// A name is checked when go/types gives it a constant value. A value is
// checked when its type is not an interface: it must be of the column's
// kind, integers of any size being one kind and floats another, as velox's
// conversion at run time requires, and a constant must fit the column's
// type. A constant string that a Set or Fill gives an enum column must be
// one of its values, or the empty string, as velox's validation requires;
// a comparison may name any. nil fits only a Set or Fill of a nullable
// column. A refusal is a *FileError at the call's line that names the
// entity and the method; all are joined. A column named by a value
// velox-gen cannot read is a warning, returned with any refusal, by file
// and line; the statement checks it when it runs. So is a relation or an
// entity named by such a value, whose conditions are not checked. A call in another package is not seen: velox
// checks it when its statement runs, against the entity's EntityTable.
//
// It also returns the EntityTables: the entities each entity's EntityTable
// holds for the conditions by name the behaviour gives (ADR 0199).
func (c *Cache) CheckBehaviour(ctx context.Context, dir, pattern string, g *Graph, bound map[string]Bound, mixins map[string][]MixinBound, env []string) (*EntityTables, []string, error) {
	if err := edgeSchemaBehaviour(g, bound, mixins); err != nil {
		return nil, nil, err
	}
	var roots []edgeRoot
	pkgs := []string{g.Package}
	for _, e := range g.Entities {
		for _, mb := range mixins[e.Name] {
			for _, k := range slices.Sorted(maps.Keys(mb.Methods)) {
				roots = append(roots, edgeRoot{entity: e.Name, pkg: mb.PkgPath, typ: mb.Name, method: k, mixin: true})
			}
			if !slices.Contains(pkgs, mb.PkgPath) {
				pkgs = append(pkgs, mb.PkgPath)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(bound)) {
		b := bound[name]
		for k, ok := range map[string]bool{"Policy": b.Policy, "Hooks": b.Hooks, "Interceptors": b.Interceptors} {
			if ok {
				roots = append(roots, edgeRoot{entity: name, pkg: g.Package, typ: name, method: k})
			}
		}
	}
	var vias []edgeRoot
	for _, e := range g.Entities {
		for _, r := range viaRoots(g, e) {
			vias = append(vias, r)
			if !slices.Contains(pkgs, r.pkg) {
				pkgs = append(pkgs, r.pkg)
			}
		}
	}
	if len(roots) == 0 && len(vias) == 0 {
		return &EntityTables{}, nil, nil
	}
	pattern = strings.TrimSpace(pattern)
	sc, err := c.checkSources(ctx, dir, g.Package, pattern, pkgs, env)
	if err != nil {
		return nil, nil, err
	}
	sc.skip = schemaTypes(g, mixins)
	roots = append(roots, promotedRoots(sc, g, bound, mixins, roots)...)
	slices.SortFunc(roots, func(a, b edgeRoot) int {
		return strings.Compare(a.entity+"."+a.typ+"."+a.method, b.entity+"."+b.typ+"."+b.method)
	})
	ck := newBehaviourCheck(sc, g)
	ck.open = unnamedMixin(g)
	for _, r := range roots {
		if err := ck.checkRoot(r); err != nil {
			return nil, nil, err
		}
	}
	for _, r := range vias {
		if err := ck.checkVias(r); err != nil {
			return nil, nil, err
		}
	}
	tables := ck.tables()
	if len(ck.errs) > 0 {
		return tables, ck.warningList(), errors.Join(byLine(dedupe(ck.errs))...)
	}
	return tables, ck.warningList(), nil
}

// checkRoot checks the uses that the behaviour method r reaches, and opens
// the tables when it reaches code velox-gen does not see.
func (ck *behaviourCheck) checkRoot(r edgeRoot) error {
	sc := ck.sc
	key, err := sc.methodKey(r)
	if err != nil || key == "" {
		return err
	}
	if sc.decls[key] == nil && !veloxOwn(key) {
		ck.openWith(fmt.Sprintf("%s.%s, a behaviour of %s, is declared in a package velox-gen does not read", r.typ, r.method, r.entity))
	}
	w := sc.walk(key)
	ck.errs = append(ck.errs, w.errs...)
	if len(w.hidden) > 0 {
		ck.openWith(fmt.Sprintf("%s.%s, a behaviour of %s, reaches %s", r.typ, r.method, r.entity, w.hidden[0]))
	}
	for _, u := range w.uses {
		ck.check(r, u)
	}
	return nil
}

// EntityTables are the entities each entity's EntityTable holds: those its
// own and its mixins' behaviour, and the Where of a Via to it, name by a
// constant in velox.HasEdge, HasEdgeWith, FieldInSelect and
// FieldInSelectRaw. A condition inside HasEdgeWith or FieldInSelect is
// resolved against its target, so the names it holds go in the target's
// table.
type EntityTables struct {
	// Open is why velox-gen cannot tell what some behaviour names, "" when
	// it can: a name it cannot read, a mixin it cannot name, or code it does
	// not see in a package that imports velox. Every descriptor then names
	// the package's table of every entity.
	Open string
	// Need are, by entity name, the names of the entities its table holds,
	// sorted. An entity that needs none is not there.
	Need map[string][]string
}

// veloxOwn reports whether key, an import path or an objKey, is of velox's
// own module.
func veloxOwn(key string) bool {
	return key == veloxPkg || strings.HasPrefix(key, veloxPkg+".") || strings.HasPrefix(key, veloxPkg+"/")
}

// unnamedMixin is why velox-gen cannot see a mixin's behaviour, "" when it
// can: an entity lists a mixin whose type has no name, which velox reads
// and velox-gen cannot find.
func unnamedMixin(g *Graph) string {
	for _, e := range g.Entities {
		for _, m := range e.Mixins {
			if m.Name == "" || m.PkgPath == "" {
				return e.Name + " lists a mixin of a type with no name"
			}
		}
	}
	return ""
}

// promotedRoots are the behaviour methods velox reads that no root of roots
// names: a Policy, Hooks or Interceptors method that the schema type of an
// entity with behaviour has through an embedded struct, which neither
// SchemaMethods nor MixinBehaviour reads.
func promotedRoots(sc *sources, g *Graph, bound map[string]Bound, mixins map[string][]MixinBound, roots []edgeRoot) []edgeRoot {
	var out []edgeRoot
	for _, e := range g.Entities {
		b := bound[e.Name]
		where := slices.ContainsFunc(e.Vias, func(v *Via) bool { return v.Where > 0 })
		if !b.Policy && !b.Hooks && !b.Interceptors && len(mixins[e.Name]) == 0 && !where {
			continue // no Schema value: velox reads no behaviour of it
		}
		for _, k := range behaviourKinds {
			r := edgeRoot{entity: e.Name, pkg: g.Package, typ: e.Name, method: k}
			if slices.ContainsFunc(roots, func(x edgeRoot) bool { return x.entity == r.entity && x.typ == r.typ && x.method == k }) {
				continue
			}
			if key, err := sc.methodKey(r); err == nil && key != "" {
				out = append(out, r)
			}
		}
	}
	return out
}

// schemaTypes are the objKeys of the schema types and the mixins of g,
// whose methods a behaviour that names the type does not reach: velox
// reads their behaviour methods as roots.
func schemaTypes(g *Graph, mixins map[string][]MixinBound) map[string]bool {
	skip := map[string]bool{}
	for _, e := range g.Entities {
		skip[g.Package+"."+e.Name] = true
		for _, m := range e.Mixins {
			if m.PkgPath != "" && m.Name != "" {
				skip[m.PkgPath+"."+m.Name] = true
			}
		}
	}
	for _, ms := range mixins {
		for _, m := range ms {
			skip[m.PkgPath+"."+m.Name] = true
		}
	}
	return skip
}

// edgeRoot is a behaviour method, method of the type typ of the package at
// pkg, for entity; mixin says typ is a mixin the entity lists.
type edgeRoot struct {
	entity, pkg, typ, method string
	mixin                    bool
	// via names the edge.Via whose Where conditions the method gives, as
	// "User's Via published_posts"; entity is then the Via's target.
	via string
}

// dedupe drops the errors whose text an earlier one has: one call is
// reached from many roots.
func dedupe(errs []error) []error {
	seen := map[string]bool{}
	var out []error
	for _, e := range errs {
		if !seen[e.Error()] {
			seen[e.Error()] = true
			out = append(out, e)
		}
	}
	return out
}

// sources are type-checked packages, by import path.
type sources struct {
	c     *Cache // parses the files
	fset  *token.FileSet
	pkgs  map[string]*types.Package
	info  *types.Info
	decls map[string]ast.Node // a package-level function, method or variable by objKey
	memo  map[string]walked   // what a walk found, once it is complete
	// active are the walks under way, by key: their depth in the stack of
	// walks. low is the least depth of one that the current walk reached
	// again, through a cycle.
	active map[string]int
	low    int
	// std and usesVelox say, by import path, that a package is of the
	// standard library, and that it imports velox, at any depth.
	std, usesVelox map[string]bool
	// skip are the objKeys of the schema and mixin types, whose methods a
	// body that names the type does not reach (schemaTypes).
	skip map[string]bool
}

// walked is what a body names: its calls that name relations and columns,
// and the errors of the relations it names with a value velox-gen cannot
// read.
type walked struct {
	uses []use
	errs []error
	// hidden names the code the body reaches that velox-gen does not see
	// and that can make a condition by name (sources.object).
	hidden []string
}

// use is one call that names a relation or a column.
type use struct {
	kind useKind
	// chain are the relations from the root's entity to the entity the
	// call names: those of the HasEdgeWith calls that hold it. A
	// mutation's or a row's call names the root's entity, whatever chain.
	chain []string
	pos   token.Pos
	call  ast.Expr // the call, for errors
	named ast.Expr // the call that names the column, for the errors of its name
	name  string   // the name, "" when it is not a constant
	// unread says the name, a FieldInSelect's entity, is not a constant:
	// an empty name is one, which names nothing.
	unread bool
	// entity and key are a FieldInSelect's target entity and its key column,
	// key "" when it is not a constant. name is the call's own column.
	entity, key string
	op          string // the operator, FieldEQ's EQ, or the method: Set, Value, …
	args        []ast.Expr
	// spread says the values are passed as a slice (FieldIn(name, vs...)), which
	// velox-gen does not read.
	spread bool
}

// useKind is what a use names.
type useKind uint8

const (
	useEdge     useKind = iota // velox.HasEdge(name) or HasEdgeWith(name, ...)
	useColumn                  // velox.FieldEQ(name, v) and the other Field functions
	useMutation                // a *velox.Mutation's or a velox.Row's method
	useSub                     // velox.FieldInSelect(column, entity, key, ...) or FieldInSelectRaw(reason, ...)
)

// subStep is the chain step that a FieldInSelect's conditions are after: the
// conditions name the columns of the entity it names, and no relation reaches
// it. A relation's name never starts with it.
const subStep = "@"

// prefixed is u after the relations prefix.
func (u use) prefixed(prefix []string) use {
	if len(prefix) > 0 {
		u.chain = append(slices.Clone(prefix), u.chain...)
	}
	return u
}

// objKey names a package-level object across packages: "path.Name", or
// "path.Type.Method" for a method. Objects that export data gives and those
// a type-check from source gives differ, but their keys are equal.
func objKey(obj types.Object) string {
	if obj == nil || obj.Pkg() == nil {
		return ""
	}
	if fn, ok := obj.(*types.Func); ok {
		if recv := fn.Signature().Recv(); recv != nil {
			t := recv.Type()
			if p, ok := t.(*types.Pointer); ok {
				t = p.Elem()
			}
			if n, ok := types.Unalias(t).(*types.Named); ok {
				return obj.Pkg().Path() + "." + n.Obj().Name() + "." + obj.Name()
			}
			return ""
		}
	}
	if obj.Parent() != obj.Pkg().Scope() {
		return ""
	}
	return obj.Pkg().Path() + "." + obj.Name()
}

// checkSources type-checks the packages at paths from source. schemaPath is
// the import path of the schema package, which pattern names in dir.
func (c *Cache) checkSources(ctx context.Context, dir, schemaPath, pattern string, paths []string, env []string) (*sources, error) {
	all, exp, err := c.listSources(ctx, dir, schemaPath, pattern, paths, env)
	if err != nil {
		return nil, err
	}
	sc := &sources{
		c:    c,
		fset: c.fset,
		pkgs: map[string]*types.Package{},
		info: &types.Info{
			Types:      map[ast.Expr]types.TypeAndValue{},
			Defs:       map[*ast.Ident]types.Object{},
			Uses:       map[*ast.Ident]types.Object{},
			Selections: map[*ast.SelectorExpr]*types.Selection{},
		},
		decls:     map[string]ast.Node{},
		memo:      map[string]walked{},
		active:    map[string]int{},
		std:       map[string]bool{},
		usesVelox: map[string]bool{},
	}
	for path, p := range all {
		sc.std[path] = p.Standard
		sc.usesVelox[path] = slices.Contains(p.Deps, veloxPkg)
	}
	imp := importer.ForCompiler(sc.fset, "gc", func(path string) (io.ReadCloser, error) {
		f, ok := exp[path]
		if !ok {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(f)
	})
	for _, path := range paths {
		p := all[path]
		if p == nil {
			return nil, fmt.Errorf("go list did not list %s", path)
		}
		if p.Error != nil {
			return nil, errors.New(compileError(p.Error.Err))
		}
		if err := sc.check(imp, path, p); err != nil {
			return nil, err
		}
	}
	return sc, nil
}

// listedSource is a package as go list -json reports it to checkSources.
type listedSource struct {
	ImportPath, Export, Dir string
	GoFiles, Deps           []string
	Standard                bool
	Error                   *struct{ Err string }
}

// listSources runs go list -export on pattern and the paths but schemaPath,
// and their dependencies. It returns each listed package, and the export
// data file of each, by import path.
func (c *Cache) listSources(ctx context.Context, dir, schemaPath, pattern string, paths []string, env []string) (map[string]*listedSource, map[string]string, error) {
	args := []string{"list", "-e", "-export", "-deps", "-json=ImportPath,Export,Dir,GoFiles,Deps,Standard,Error"}
	targets := []string{pattern}
	for _, p := range paths {
		if p != schemaPath {
			targets = append(targets, p)
		}
	}
	out, stderr, err := c.run(ctx, dir, env, append(args, targets...)...)
	if err != nil {
		return nil, nil, fmt.Errorf("go list -export %s: %w\n%s", strings.Join(targets, " "), err, strings.TrimSpace(stderr))
	}
	exp := map[string]string{}
	all := map[string]*listedSource{}
	dec := json.NewDecoder(strings.NewReader(out))
	for {
		var p listedSource
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, nil, fmt.Errorf("reading go list output: %w", err)
		}
		all[p.ImportPath] = &p
		if p.Export != "" {
			exp[p.ImportPath] = p.Export
		}
	}
	return all, exp, nil
}

// check parses and type-checks the package p at path, and records its
// declarations.
func (sc *sources) check(imp types.Importer, path string, p *listedSource) error {
	var files []*ast.File
	for _, name := range p.GoFiles {
		f, err := sc.c.parsePath(filepath.Join(p.Dir, name), 0)
		if err != nil {
			return err
		}
		files = append(files, f)
	}
	tp, err := (&types.Config{Importer: imp}).Check(path, sc.fset, files, sc.info)
	if err != nil {
		return fmt.Errorf("type-checking %s: %w", path, err)
	}
	sc.pkgs[path] = tp
	for _, f := range files {
		for _, d := range f.Decls {
			sc.recordDecl(d)
		}
	}
	return nil
}

// recordDecl records, by objKey, the body of the function d declares, or
// the value of each variable or constant it declares: its own when the
// spec has one per name, else the whole spec.
func (sc *sources) recordDecl(d ast.Decl) {
	switch d := d.(type) {
	case *ast.FuncDecl:
		if k := objKey(sc.info.Defs[d.Name]); k != "" && d.Body != nil {
			sc.decls[k] = d.Body
		}
	case *ast.GenDecl:
		for _, s := range d.Specs {
			vs, ok := s.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, n := range vs.Names {
				k := objKey(sc.info.Defs[n])
				switch {
				case k == "":
				case len(vs.Values) == len(vs.Names):
					// var a, b = x, y: a is x alone.
					sc.decls[k] = vs.Values[i]
				default:
					sc.decls[k] = vs
				}
			}
		}
	}
}

// methodKey is the objKey of r's method, which r's type may have through
// an embedded struct; "" when it has none.
func (sc *sources) methodKey(r edgeRoot) (string, error) {
	p := sc.pkgs[r.pkg]
	if p == nil {
		return "", fmt.Errorf("velox-gen did not read package %s", r.pkg)
	}
	tn, ok := p.Scope().Lookup(r.typ).(*types.TypeName)
	if !ok {
		return "", nil
	}
	obj, _, _ := types.LookupFieldOrMethod(tn.Type(), true, p, r.method)
	return objKey(obj), nil
}

// walk returns the calls the body of the object at key makes that name
// relations and columns, and those of the package-level objects it names:
// a call in a function the body names counts as the body's.
//
// A cycle ends at a walk under way, which adds what the rest of the cycle
// reaches itself. What the walks inside the cycle found lacks it, so only
// the walk that the cycle returns to keeps its result for later.
func (sc *sources) walk(key string) walked {
	if w, ok := sc.memo[key]; ok {
		return w
	}
	if d, ok := sc.active[key]; ok {
		sc.low = min(sc.low, d)
		return walked{}
	}
	d := len(sc.active)
	sc.active[key] = d
	outer := sc.low
	sc.low = math.MaxInt
	var w walked
	if n := sc.decls[key]; n != nil {
		sc.inspect(n, nil, &w)
	}
	delete(sc.active, key)
	if sc.low >= d {
		sc.memo[key] = w
	}
	sc.low = min(outer, sc.low)
	return w
}

// inspect adds to w the calls n makes, after the relations prefix.
func (sc *sources) inspect(n ast.Node, prefix []string, w *walked) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			return sc.call(n, prefix, w)
		case *ast.SelectorExpr:
			if s := sc.info.Selections[n]; s != nil && s.Kind() == types.FieldVal {
				sc.field(s.Obj(), w)
			}
		case *ast.Ident:
			obj := sc.info.Uses[n]
			if f, ok := obj.(*types.Func); ok {
				obj = f.Origin() // a generic function's body, not its instance's
			}
			if k := objKey(obj); k != "" && sc.decls[k] != nil {
				sc.add(sc.walk(k), prefix, w)
				return true
			}
			sc.object(obj, prefix, w)
		}
		return true
	})
}

// add adds sub, what a body that w's body names reaches, to w after the
// relations prefix.
func (sc *sources) add(sub walked, prefix []string, w *walked) {
	for _, u := range sub.uses {
		w.uses = append(w.uses, u.prefixed(prefix))
	}
	w.errs = append(w.errs, sub.errs...)
	w.hidden = append(w.hidden, sub.hidden...)
}

// object adds to w what naming obj reaches when velox-gen recorded no body
// of it. A type of a package read from source reaches its methods, which an
// interface may call. Hidden are an object of a package that hides
// conditions (hides), and a method of an interface that is not velox's or
// the standard library's, whose implementations velox-gen does not know.
func (sc *sources) object(obj types.Object, prefix []string, w *walked) {
	if obj == nil || obj.Pkg() == nil {
		return
	}
	path := obj.Pkg().Path()
	switch obj := obj.(type) {
	case *types.Func:
		if recv := obj.Signature().Recv(); recv != nil && types.IsInterface(recv.Type()) {
			if !sc.known(path) {
				w.hidden = append(w.hidden, "the interface method "+obj.FullName())
			}
			return
		}
	case *types.TypeName:
		if sc.read(path) {
			sc.methods(obj, prefix, w)
			return
		}
	case *types.Var:
		if obj.IsField() {
			return // a selector's field is field's; a literal's key sets one
		}
	default:
		return
	}
	if sc.hides(path) {
		w.hidden = append(w.hidden, path+"."+obj.Name())
	}
}

// methods adds to w what the methods of the type tn, of a package read from
// source, reach: a value of it in a behaviour may be called through an
// interface, as a privacy rule is. A schema or mixin type reaches none.
func (sc *sources) methods(tn *types.TypeName, prefix []string, w *walked) {
	if sc.skip[objKey(tn)] || tn.IsAlias() {
		return
	}
	n, ok := tn.Type().(*types.Named)
	if !ok {
		return
	}
	for sel := range types.NewMethodSet(types.NewPointer(n)).Methods() {
		m, ok := sel.Obj().(*types.Func)
		if !ok || m.Pkg() == nil {
			continue
		}
		if k := objKey(m); k != "" && sc.decls[k] != nil {
			sc.add(sc.walk(k), prefix, w)
		} else if sc.hides(m.Pkg().Path()) {
			w.hidden = append(w.hidden, "the method "+m.FullName())
		}
	}
}

// field adds to w, as hidden, the read of the struct field f when it holds
// code, a func or an interface, and its struct is neither velox's nor the
// standard library's: a mixin's field the schema sets, say, whose code
// velox-gen does not see.
func (sc *sources) field(f types.Object, w *walked) {
	if f.Pkg() == nil || sc.known(f.Pkg().Path()) || !holdsCode(f.Type()) {
		return
	}
	w.hidden = append(w.hidden, "the field "+f.Pkg().Path()+"."+f.Name())
}

// holdsCode reports whether a value of type t holds a func or an interface:
// is one, or a slice, an array, a map or a pointer of one.
func holdsCode(t types.Type) bool {
	for range 4 {
		switch u := t.Underlying().(type) {
		case *types.Signature, *types.Interface:
			return true
		case *types.Slice:
			t = u.Elem()
		case *types.Array:
			t = u.Elem()
		case *types.Map:
			t = u.Elem()
		case *types.Pointer:
			t = u.Elem()
		default:
			return false
		}
	}
	return false
}

// known reports whether the package at path is velox's own or the standard
// library's, which make no condition by a name velox-gen does not see.
func (sc *sources) known(path string) bool {
	return veloxOwn(path) || sc.std[path]
}

// read reports whether velox-gen read the package at path from source.
func (sc *sources) read(path string) bool {
	_, ok := sc.pkgs[path]
	return ok
}

// hides reports whether code of the package at path can make a condition
// by name that velox-gen does not see: it imports velox, is neither velox's
// own nor the standard library's, and velox-gen did not read it.
func (sc *sources) hides(path string) bool {
	return !sc.known(path) && !sc.read(path) && sc.usesVelox[path]
}

// call adds to w the call c, when it names a relation or a column, and
// reports whether ast.Inspect should look inside c: false when call has
// inspected what c holds itself.
func (sc *sources) call(c *ast.CallExpr, prefix []string, w *walked) bool {
	switch fn := sc.veloxFunc(c); {
	case fn == "HasEdge" || fn == "HasEdgeWith":
		// A relation named by a value velox-gen cannot read is a warning, and
		// its conditions, whose entity is not known, are not checked.
		name, ok := sc.constName(c.Args[0])
		w.uses = append(w.uses, use{kind: useEdge, chain: prefix, pos: c.Pos(), call: c, name: name, unread: !ok})
		if ok {
			sc.inspectAll(c.Args[1:], append(slices.Clone(prefix), name), w)
		}
		return false
	case fn == "FieldInSelect" && len(c.Args) >= 3, fn == "FieldInSelectRaw" && len(c.Args) >= 4:
		args := c.Args
		if fn == "FieldInSelectRaw" {
			args = args[1:] // after the reason, which velox checks
		}
		entity, ok := sc.constName(args[1])
		u := use{kind: useSub, chain: prefix, pos: c.Pos(), call: c, entity: entity, unread: !ok,
			name: sc.constString(args[0]), key: sc.constString(args[2])}
		w.uses = append(w.uses, u)
		if ok {
			sc.inspectAll(args[3:], append(slices.Clone(prefix), subStep+entity), w)
		}
		return false
	case fieldOps[fn]:
		name, ok := sc.constName(c.Args[0])
		w.uses = append(w.uses, use{kind: useColumn, chain: prefix, pos: c.Pos(), call: c, named: c, name: name, unread: !ok,
			op: strings.TrimPrefix(fn, "Field"), args: c.Args[1:], spread: c.Ellipsis.IsValid()})
		sc.inspectAll(c.Args, prefix, w)
		return false
	case fn == "HasColumns" || fn == "HasCleared":
		// Each name is a column of the entity whose write the condition
		// sees, as a Mutation's Value names one.
		for _, a := range c.Args {
			name, ok := sc.constName(a)
			w.uses = append(w.uses, use{kind: useMutation, pos: a.Pos(), call: c, name: name, unread: !ok, op: fn})
		}
		sc.inspectAll(c.Args, prefix, w)
		return false
	}
	sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	if !ok {
		return true
	}
	fn, _ := sc.info.Uses[sel.Sel].(*types.Func)
	switch recvName(fn) {
	case veloxPkg + ".Mutation", enginePkg + ".Row":
		switch fn.Name() {
		case "Set", "Fill", "Value", "IsZero", "Cleared":
		default:
			return true
		}
		if len(c.Args) == 0 {
			return true
		}
		name, ok := sc.constName(c.Args[0])
		w.uses = append(w.uses, use{kind: useMutation, pos: c.Pos(), call: c, name: name, unread: !ok, op: fn.Name(), args: c.Args[1:]})
		sc.inspectAll([]ast.Expr{sel.X}, prefix, w)
		sc.inspectAll(c.Args, prefix, w)
		return false
	}
	return true
}

// inspectAll inspects each of xs.
func (sc *sources) inspectAll(xs []ast.Expr, prefix []string, w *walked) {
	for _, x := range xs {
		sc.inspect(x, prefix, w)
	}
}

// recvName is "path.Type" of the type whose method fn is, "" when fn is
// not a method of a named type.
func recvName(fn *types.Func) string {
	if fn == nil || fn.Signature().Recv() == nil {
		return ""
	}
	t := fn.Signature().Recv().Type()
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.Obj().Pkg() == nil {
		return ""
	}
	return n.Obj().Pkg().Path() + "." + n.Obj().Name()
}

// fieldOps are velox's functions that name a column.
var fieldOps = map[string]bool{
	"FieldEQ": true, "FieldNEQ": true, "FieldGT": true, "FieldGTE": true, "FieldLT": true, "FieldLTE": true,
	"FieldIn": true, "FieldNotIn": true, "FieldContains": true, "FieldHasPrefix": true, "FieldHasSuffix": true,
	"FieldEqualFold": true, "FieldContainsFold": true, "FieldIsNull": true, "FieldNotNull": true,
}

// veloxFunc returns the name of velox's function that c calls with at
// least one argument, "" when c calls another.
func (sc *sources) veloxFunc(c *ast.CallExpr) string {
	var id *ast.Ident
	switch f := ast.Unparen(c.Fun).(type) {
	case *ast.SelectorExpr:
		id = f.Sel
	case *ast.Ident:
		id = f
	default:
		return ""
	}
	fn, ok := sc.info.Uses[id].(*types.Func)
	if !ok || fn.Pkg() == nil || fn.Pkg().Path() != veloxPkg || fn.Signature().Recv() != nil || len(c.Args) == 0 {
		return ""
	}
	return fn.Name()
}

// constString returns the string x is a constant of, "" when it is not one.
func (sc *sources) constString(x ast.Expr) string {
	s, _ := sc.constName(x)
	return s
}

// constName returns the string x is a constant of, and whether it is one.
func (sc *sources) constName(x ast.Expr) (string, bool) {
	if tv := sc.info.Types[x]; tv.Value != nil && tv.Value.Kind() == constant.String {
		return constant.StringVal(tv.Value), true
	}
	return "", false
}
