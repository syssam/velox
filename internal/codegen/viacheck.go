package codegen

import (
	"fmt"
	"go/ast"
	"go/types"
	"slices"
)

// edgePkg is the import path of the schema DSL's edge package.
const edgePkg = "github.com/syssam/velox/schema/edge"

// viaRoots are the Edges methods that may declare e's edge.Via edges with
// Where conditions: the schema's and those of the mixins it lists, which
// are named types that are not generic. None when e has no such Via.
func viaRoots(g *Graph, e *Entity) []edgeRoot {
	if !slices.ContainsFunc(e.Vias, func(v *Via) bool { return v.Where > 0 }) {
		return nil
	}
	var roots []edgeRoot
	for _, m := range e.Mixins {
		if m.PkgPath != "" && m.Name != "" && !m.Generic {
			roots = append(roots, edgeRoot{entity: e.Name, pkg: m.PkgPath, typ: m.Name, method: "Edges", mixin: true})
		}
	}
	return append(roots, edgeRoot{entity: e.Name, pkg: g.Package, typ: e.Name, method: "Edges"})
}

// viaOf is e's edge.Via named name, or nil.
func viaOf(e *Entity, name string) *Via {
	for _, v := range e.Vias {
		if v.Name == name {
			return v
		}
	}
	return nil
}

// checkVias checks the conditions given to the Where of each edge.Via the
// Edges method of r declares, for r's entity, against the Via's target, as
// a Policy's are checked against its entity. A Via the method does not
// name by a constant is not checked: velox checks it when it resolves.
func (ck *behaviourCheck) checkVias(r edgeRoot) error {
	key, err := ck.sc.methodKey(r)
	if err != nil || key == "" {
		return err
	}
	body := ck.sc.decls[key]
	e := ck.g.Entity(r.entity)
	if body == nil || e == nil {
		return nil
	}
	ast.Inspect(body, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		name, ok := ck.sc.viaWhere(c)
		if !ok {
			return true
		}
		v := viaOf(e, name)
		if v == nil {
			if name == "" {
				pos := ck.sc.fset.Position(c.Pos())
				ck.openWith(fmt.Sprintf("%s:%d gives the Where of a Via velox-gen cannot name", pos.Filename, pos.Line))
			}
			return true
		}
		var w walked
		ck.sc.inspectAll(c.Args, nil, &w)
		ck.errs = append(ck.errs, w.errs...)
		if len(w.hidden) > 0 {
			ck.openWith(fmt.Sprintf("the Where of %s's Via %s reaches %s", e.Name, v.Name, w.hidden[0]))
		}
		vr := r
		vr.entity, vr.via = v.Target, e.Name+"'s Via "+v.Name
		for _, u := range w.uses {
			ck.check(vr, u)
		}
		return true
	})
	return nil
}

// viaWhere reports whether c is a call of an edge.ViaBuilder's Where, and
// gives the name of its Via: the constant first argument of the edge.Via
// call its receiver is built from, "" when that is not a constant.
func (sc *sources) viaWhere(c *ast.CallExpr) (string, bool) {
	sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Where" {
		return "", false
	}
	fn, _ := sc.info.Uses[sel.Sel].(*types.Func)
	if recvName(fn) != edgePkg+".ViaBuilder" {
		return "", false
	}
	x := ast.Unparen(sel.X)
	for {
		call, ok := x.(*ast.CallExpr)
		if !ok {
			return "", true
		}
		var id *ast.Ident
		switch f := ast.Unparen(call.Fun).(type) {
		case *ast.SelectorExpr:
			id = f.Sel
		case *ast.Ident:
			id = f
		}
		if id == nil {
			return "", true
		}
		f, _ := sc.info.Uses[id].(*types.Func)
		if f != nil && f.Pkg() != nil && f.Pkg().Path() == edgePkg && f.Name() == "Via" && f.Signature().Recv() == nil && len(call.Args) > 0 {
			return sc.constString(call.Args[0]), true
		}
		s, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
		if !ok {
			return "", true
		}
		x = ast.Unparen(s.X) // another ViaBuilder method, such as Comment
	}
}
