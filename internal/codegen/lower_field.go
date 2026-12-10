package codegen

import (
	"cmp"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/syssam/velox/internal/codegen/loadjson"
	"github.com/syssam/velox/plugin"
)

// nilKinds are the kinds of Go types whose zero value is nil, so a field of one
// is never a pointer: nil already means NULL. They are the kinds a column can
// hold NULL for without a pointer; rule 49 refuses a JSON field of any other
// kind that holds nil.
var nilKinds = map[string]bool{"slice": true, "map": true, "ptr": true}

// field lowers the field f, column i of e (nil for a join entity).
func (s *entState) field(e *Entity, i int, f *Field) *OutField {
	at := fieldLoc(f)
	o := &OutField{
		GoName: f.GoName, Column: f.Column, Name: f.Name, Comment: f.Comment,
		Sensitive: f.Sensitive, Immutable: f.Immutable, Version: f.Version, JSON: f.Type == "json", Implicit: f.Implicit != "",
	}
	if reserved[f.GoName] {
		s.fail(at, "its Go name %s is reserved: it is a method of the entity", f.GoName)
	}
	o.DBDefault = dbDefaultDialects(f.SchemaDefault)
	if e != nil && f.Nillable {
		// A Required edge whose key is NULL-able: velox refuses it nil, as
		// ent's create check does, since the database cannot.
		for _, ed := range e.Edges {
			if ed.Required && ed.Field == f.Name && ownFK(ed) {
				o.RequiredEdge = ed.Name
			}
		}
	}
	elem, kind := s.elemType(f, at)
	o.ElemType = elem
	// Only Nillable makes a pointer: a Default never changes the Go type.
	o.Pointer = f.Nillable && i != 0 && !nilKinds[kind]
	// A column holds NULL when the plugin model's Nullable says so: a
	// Nillable field, or an Optional JSON one. A pointer says so itself; a
	// slice or a map, whose nil is NULL there, says it in its ColumnDescriptor: a
	// JSON one, and a Nillable bytes field.
	o.NilIsNull = i != 0 && !o.Pointer && (kind == "slice" || kind == "map") &&
		(o.JSON && (f.Optional || f.Nillable) || f.Type == "bytes" && f.Nillable)
	// An Optional field that is a value is unset at its zero value, which
	// its validators let pass.
	// A bytes field is a slice, never a pointer, and nil is unset.
	if f.Optional && !o.Pointer && i != 0 && (!nilKinds[kind] || f.Type == "bytes") {
		o.Unset = unset(f, o.ElemType)
	}
	o.GoType = elem
	if o.Pointer {
		o.GoType = "*" + elem
	}
	if f.GoType != nil {
		for _, p := range importNames(f.GoType) {
			s.use(p.path, p.name, at)
		}
	}
	if f.GoType == nil && f.Type == "time" {
		s.use("time", "time", at)
	}
	if o.JSON {
		// The codec: the generated file, not the core, imports encoding/json.
		s.use("encoding/json", "json", at)
	}
	var h string
	switch {
	case o.JSON:
		// Stored as JSON: no condition or order compares it, as equality and
		// order of JSON differ by dialect, so its handle only sets it.
		h = "JSONCol"
	case f.Type == "time" || elem == "time.Time":
		h = "TimeCol"
	case f.Type == "other" && decimalField(f):
		// A decimal column holds a number, whatever its Go type (a struct,
		// or text): it sums and adds as one, and on MySQL its Add and Sub
		// cast their argument to the column's type.
		h = "NumberCol"
		o.Decimal = mysqlDecimal(f)
	case numeric[kind]:
		h = "NumberCol"
	case f.Type == "enum":
		// An enum compares by equality and orders, as ent's predicates; it
		// has no Contains or Like, which no value of it would need.
		h = "Col"
	case kind == "string":
		h = "StringCol"
	case f.Type == "other":
		// Its own SQL type (a range, a point): the database compares and
		// orders it.
		h = "OtherCol"
	default:
		h = "Col"
	}
	if o.Pointer {
		h = "Null" + h
	}
	o.Handle = fmt.Sprintf("velox.%s[%s, %s]", h, s.name, elem)
	if f.Sensitive && f.StructTag != "" && reflect.StructTag(f.StructTag).Get("json") != "-" {
		s.fail(at, "a Sensitive field's StructTag must not expose it to JSON")
	}
	switch {
	case f.StructTag != "":
		o.Tag = quoteTag(f.StructTag)
	case f.Sensitive, f.Implicit != "":
		// An implicit key is ent's unexported field: the edge is how JSON
		// and String show it.
		o.Tag = quoteTag(`json:"-"`)
	case !o.Pointer && !f.Optional && (scalar(f, kind) || kind == "struct" || kind == "array"):
		// A required value is always there: omitempty would drop a stored 0,
		// false or "", omitzero a zero time, and a client could not tell it
		// from a missing field.
		o.Tag = quoteTag(fmt.Sprintf(`json:"%s"`, f.Name))
	case !o.Pointer && (kind == "struct" || kind == "array"):
		// An optional struct or array: omitempty never omits one, and
		// omitzero omits its zero value, such as a zero time.Time or UUID.
		o.Tag = quoteTag(fmt.Sprintf(`json:"%s,omitzero"`, f.Name))
	default:
		o.Tag = quoteTag(fmt.Sprintf(`json:"%s,omitempty"`, f.Name))
	}
	s.defaults(e, f, o, at)
	o.DefaultDoc = s.defaultDoc(f, o)
	s.checks(e, f, o, at)
	return o
}

// defaultDoc is the sentence that says what an insert of f's zero value
// stores, when f has a default that replaces it, and "" otherwise. An
// insert fills a default into a zero field before its setters and hooks
// run, so a setter stores the zero over it (ADR 0082). A constant default
// that is itself the zero value replaces nothing a value field can hold.
// A Nillable field's sentence names SetNull, whose NULL an insert stores
// over the default (ADR 0124).
func (s *entState) defaultDoc(f *Field, o *OutField) string {
	if o.Implicit {
		return ""
	}
	h := s.out.Handles + "." + o.GoName
	var what, zero string // the default as said, and the zero a setter stores
	switch {
	case o.DefaultCode != "":
		var lit string
		lit, zero = constDefault(f, o)
		if lit == "" && !o.Pointer {
			return "" // the default is the zero value
		}
		what = "the default, " + cmp.Or(lit, o.DefaultCode)
	case f.DefaultFunc:
		what = "the value of its default function"
	case o.DefaultFuncCode != "" && f.Type == "json" && sliceLiteral(f.Default, o.ElemType) != "":
		what = "the default, " + sliceLiteral(f.Default, o.ElemType)
	case o.DefaultFuncCode != "":
		what = "the schema's default"
	default:
		return ""
	}
	if o.Pointer {
		return fmt.Sprintf("An insert of nil stores %s; %s.SetNull() in the insert stores NULL.", what, h)
	}
	if f.Nillable {
		return fmt.Sprintf("An insert of the zero value stores %s; %s.SetNull() in the insert stores NULL.", what, h)
	}
	if zero == "" {
		return fmt.Sprintf("An insert of the zero value stores %s.", what)
	}
	return fmt.Sprintf("An insert of the zero value stores %s; %s.Set(%s) in the insert stores %[3]s.", what, h, zero)
}

// constDefault is f's constant default as a doc comment says it, "" when it
// is the zero value of f's type, and that zero as a setter's argument, ""
// when the zero is no value of the field (an enum's).
func constDefault(f *Field, o *OutField) (lit, zero string) {
	raw := strings.TrimSpace(string(f.Default))
	switch {
	case f.Type == "bool":
		if raw == "false" {
			return "", "false"
		}
		return raw, "false"
	case numeric[f.Type]:
		if v, err := strconv.ParseFloat(raw, 64); err == nil && v == 0 {
			return "", "0"
		}
		return raw, "0"
	case f.Type == "string":
		var v string
		_ = json.Unmarshal(f.Default, &v)
		if v == "" {
			return "", `""`
		}
		return strconv.Quote(v), `""`
	}
	return o.DefaultCode, ""
}

// scalar reports whether f holds a bool, a number, a string or an enum: a
// value that has a zero that is a real value, unlike a slice or a map, whose
// nil means NULL.
func scalar(f *Field, kind string) bool {
	switch f.Type {
	case "bool", "string", "enum":
		return true
	}
	return numeric[f.Type] && kind != "slice" && kind != "map"
}

func quoteTag(tag string) string {
	if strings.Contains(tag, "`") {
		return strconv.Quote(tag)
	}
	return "`" + tag + "`"
}

// elemType is the Go type of f without a pointer, and the reflect kind of it.
// It declares the enum type of an enum field with no Go type.
func (s *entState) elemType(f *Field, at loc) (elem, kind string) {
	if f.GoType != nil {
		return f.GoType.Ident, f.GoType.Kind
	}
	switch {
	case f.Type == "bool", numeric[f.Type]:
		return f.Type, f.Type
	case f.Type == "string":
		return "string", "string"
	case f.Type == "bytes":
		return "[]byte", "slice"
	case f.Type == "time":
		return "time.Time", "struct"
	case f.Type == "enum":
		t := s.name + f.GoName
		en := &OutEnum{Type: t, Of: s.name + "'s " + f.Name + " field"}
		for _, v := range f.Enums {
			en.Consts = append(en.Consts, t+plugin.GoName(v.Name))
			en.Values = append(en.Values, v.Value)
		}
		// Two fields whose enum types get one name and hold the same
		// values, in any order, share the type the first declares; with
		// other values, checkDeclared reports the clash.
		for _, d := range s.l.enums {
			if d.enum.Type == t && sameEnum(d.enum, en) {
				d.users[s.name] = true
				return t, "string"
			}
		}
		s.l.enums = append(s.l.enums, &enumDecl{enum: en, schema: s.name, at: at, users: map[string]bool{s.name: true}})
		return t, "string"
	}
	s.fail(at, "a field of type %s needs a Go type", f.Type)
	return "any", "interface"
}

// sameEnum reports whether a and b have the same constants with the same
// values, in any order.
func sameEnum(a, b *OutEnum) bool {
	if len(a.Consts) != len(b.Consts) {
		return false
	}
	pairs := make(map[[2]string]bool, len(a.Consts))
	for i, c := range a.Consts {
		pairs[[2]string{c, a.Values[i]}] = true
	}
	for i, c := range b.Consts {
		if !pairs[[2]string{c, b.Values[i]}] {
			return false
		}
	}
	return true
}

// importNames pairs each import path of g with the name the type's Ident
// refers to it by: the loader's name for it, or, from a loader that writes
// none, the Ident's qualifier that is the path's usual name (guessName),
// or else the one qualifier left over.
func importNames(g *loadjson.GoType) []struct{ path, name string } {
	out := make([]struct{ path, name string }, len(g.Imports))
	if len(g.Names) == len(g.Imports) {
		for i, p := range g.Imports {
			out[i].path, out[i].name = p, g.Names[i]
		}
		return out
	}
	qs := qualifiers(g.Ident)
	names := make([]string, len(g.Imports))
	var restP []int
	for i, p := range g.Imports {
		if b := guessName(p); slices.Contains(qs, b) {
			names[i] = b
		} else {
			restP = append(restP, i)
		}
	}
	var restQ []string
	for _, q := range qs {
		if !slices.Contains(names, q) {
			restQ = append(restQ, q)
		}
	}
	for _, i := range restP {
		names[i] = guessName(g.Imports[i])
		if len(restP) == 1 && len(restQ) == 1 {
			names[i] = restQ[0]
		}
	}
	for i, p := range g.Imports {
		out[i].path, out[i].name = p, names[i]
	}
	return out
}

// qualifiers returns the package names a type expression refers to, such as
// "map[string]*http.Request" → [http], in order and once each.
func qualifiers(ident string) []string {
	var qs []string
	isID := func(c byte) bool {
		return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
	}
	for i := 0; i < len(ident); {
		if !isID(ident[i]) {
			i++
			continue
		}
		j := i
		for j < len(ident) && isID(ident[j]) {
			j++
		}
		if j < len(ident) && ident[j] == '.' && !slices.Contains(qs, ident[i:j]) {
			qs = append(qs, ident[i:j])
		}
		i = j
		if i < len(ident) && ident[i] == '.' {
			i++
			for i < len(ident) && isID(ident[i]) { // skip the selected name
				i++
			}
		}
	}
	return qs
}

// schemaPkg is the import path of the schema DSL package, whose
// FieldDescriptors reads fields' descriptors by their names.
const schemaPkg = "github.com/syssam/velox/schema"

// descriptor returns the expression of f's descriptor in the setup block,
// in plain mode: fds[i], an element of the one FieldDescriptors call that
// complete puts first in the block, which reads the schema's Mixin and
// Fields once for every descriptor the entity needs.
func (s *entState) descriptor(e *Entity, f *Field) string {
	if v, ok := s.descs[f.Name]; ok {
		return v
	}
	s.sch = true
	if s.descs == nil {
		s.descs = map[string]string{}
	}
	v := "fds[" + strconv.Itoa(len(s.names)) + "]"
	s.descs[f.Name] = v
	s.names = append(s.names, strconv.Quote(f.Name))
	s.descsOf = fmt.Sprintf("&%s.%s{}", s.l.out.SchemaName, e.Name)
	return v
}

// schemaFunc returns the expression, of the type typ, of a function of f
// that the schema holds: its descriptor's member (DefaultFunc, Validators[0]).
// ref names the function. It is the function itself, pkg.Name, when ref
// names one the generated package can import, of the type typ; else a
// variable of the setup block that reads the descriptor once.
func (s *entState) schemaFunc(e *Entity, f *Field, ref *loadjson.FuncRef, member, typ string, at loc) string {
	if ref != nil && ref.Pkg != "" && ref.Type == typ {
		if p, ok := s.l.cfg.Funcs[ref.Pkg]; ok && p.Gen {
			name := p.Name
			if ref.Pkg == s.l.out.SchemaPath {
				name, s.sch = s.l.out.SchemaName, true
			}
			if s.free(ref.Pkg, name) {
				if ref.Pkg != s.l.out.SchemaPath {
					s.use(ref.Pkg, name, at)
				}
				return name + "." + ref.Name
			}
		}
	}
	s.use(schemaPkg, s.l.vschema, at)
	fd := s.descriptor(e, f)
	v := "d" + strconv.Itoa(s.reads)
	s.reads++
	s.setup = append(s.setup, fmt.Sprintf("%s := %s.%s.(%s)", v, fd, member, typ))
	return v
}

// free reports whether the entity's file can import the package at p by
// name: no other package the generated code uses has the name.
func (s *entState) free(p, name string) bool {
	if owner, ok := s.l.owned[name]; ok && owner != p {
		return false
	}
	old, ok := s.paths[name]
	return !ok || old == p
}

// defaults writes the code of f's Default, DefaultFunc and UpdateDefault.
// A function is called by its name when it has one the generated code can
// use (see schemaFunc), and is read from the schema once otherwise, so the
// closure of a column reads no descriptor per row.
func (s *entState) defaults(e *Entity, f *Field, o *OutField, at loc) {
	elem := o.ElemType
	// call returns the column's closure, which calls the function member.
	call := func(member string, ref *loadjson.FuncRef) string {
		if f.Type == "time" && elem != "time.Time" {
			// A time default is a func() time.Time, which the builder let
			// through only for a GoType that converts from time.Time.
			s.use("time", "time", at)
			d := s.schemaFunc(e, f, ref, member, "func() time.Time", at)
			return fmt.Sprintf("func() any { return %s(%s()) }", elem, d)
		}
		d := s.schemaFunc(e, f, ref, member, "func() "+elem, at)
		return fmt.Sprintf("func() any { return %s() }", d)
	}
	if len(f.Default) > 0 {
		lit, ok := s.literal(f, elem, at)
		switch {
		case ok && lit != "":
			o.DefaultCode = lit
		case !ok:
			// An error is recorded.
		case f.Type == "json" && sliceLiteral(f.Default, elem) != "":
			lit := sliceLiteral(f.Default, elem)
			o.DefaultFuncCode = fmt.Sprintf("func() any { return %s }", lit)
		case f.Type == "bytes" || f.Type == "json":
			// Decoded on each call, so that no two rows share a slice or a map.
			// The loader refuses a Default that does not decode.
			s.use("encoding/json", "json", at)
			o.DefaultFuncCode = fmt.Sprintf("func() any { var v %s; _ = json.Unmarshal([]byte(%s), &v); return v }", elem, strconv.Quote(compact(f.Default)))
		case !f.DefaultFunc: // else DefaultFunc below replaces it, and nothing reads this
			d := s.schemaValue(e, f, "Default", at)
			o.DefaultFuncCode = fmt.Sprintf("func() any { return %s }", d)
		}
	}
	if f.DefaultFunc {
		if f.Type == "time" || f.Type == "uuid" {
			o.DefaultFuncCode = call("Default", f.DefaultRef) // their Default takes a func
		} else {
			o.DefaultFuncCode = call("DefaultFunc", f.DefaultRef)
		}
	}
	if f.UpdateDefault {
		o.UpdateDefaultCode = call("UpdateDefault", f.UpdateDefaultRef)
	}
	if f.Type == "json" && f.Optional && !f.Nillable && len(f.Default) == 0 && !f.DefaultFunc && f.GoType != nil {
		switch f.GoType.Kind {
		case "slice", "map":
			// Unset, an Optional JSON slice or map is written empty, [] or
			// {}, zero-filled (decision 0090), not NULL; it
			// reads back empty. Set to nil by an update, it is NULL.
			o.ZeroFillCode = fmt.Sprintf("func() any { return %s{} }", elem)
		case "ptr":
			// Unset, an Optional JSON pointer is written as its element's
			// zero, zero-filled as the element (decision 0090); it reads back a pointer to that zero. Set to
			// nil by an update, it is NULL.
			o.ZeroFillCode = fmt.Sprintf("func() any { return new(%s) }", strings.TrimPrefix(elem, "*"))
		}
	}
}

// schemaValue returns the expression of a value of f's descriptor, its
// member, of type any, that is not a function: a variable of the setup
// block.
func (s *entState) schemaValue(e *Entity, f *Field, member string, at loc) string {
	s.use(schemaPkg, s.l.vschema, at)
	fd := s.descriptor(e, f)
	v := "d" + strconv.Itoa(s.reads)
	s.reads++
	s.setup = append(s.setup, fmt.Sprintf("%s := %s.%s", v, fd, member))
	return v
}

// dbDefaultDialects is the dialects a field's SchemaDefault (its own, or a
// sqlschema default lowered into it) gives a database default on, as the
// velox constants its ColumnDescriptor's DBDefault lists, in a fixed order.
func dbDefaultDialects(m map[string]string) []string {
	var out []string
	for _, d := range defaultDialects {
		if m[d.key] != "" {
			out = append(out, d.name)
		}
	}
	return out
}

// defaultDialects are the dialects a SchemaDefault may name: its key, and
// the velox constant of the dialect.
var defaultDialects = [...]struct{ key, name string }{{"postgres", "velox.Postgres"}, {"mysql", "velox.MySQL"}, {"sqlite", "velox.SQLite"}}

// everyDialect reports whether the SchemaDefault m names every dialect.
func everyDialect(m map[string]string) bool { return len(dbDefaultDialects(m)) == len(defaultDialects) }
