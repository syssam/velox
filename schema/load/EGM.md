# schema/load

## Overview
`schema/load` turns schema values into the `internal/codegen/loadjson` model
JSON (version 9). It is used by the program velox-gen writes to load a user's
schema package, and by `veloxtest`. Misuse is collected as error entries in
the JSON, not returned as a Go error.

## Interface
- `[marshal.go:Marshal]` `Marshal(pkgPath string, schemas ...schema.Interface)
  ([]byte, error)`, the only exported symbol; the error is only a JSON
  encoding error.
- Output: indented `loadjson.Model{Version, Package, Schemas, Errors}`
  (`[marshal.go:Marshal]`).
- Func-valued defaults and validators are written as `FuncRef{Pkg, Name, Type,
  Why}` (`[funcref.go:funcRef]`).
- `sqlschema` annotations are lowered: indexes get `Method`, `Where`, `Desc`,
  `OpClass`; schemas get `Table`, `Collation`, `Check`
  (`[sqlschema.go:lowerIndex]`, `[sqlschema.go:lowerSchema]`).

## Invariants
- Output is deterministic: schemas sorted by name, errors stably sorted by
  schema (`[marshal.go:Marshal]`).
- A nil schema, a repeated type name, and an unnamed type are errors
  (`[marshal.go:Marshal]`, `[marshal.go:load]`).
- Panics in user schema methods are recovered and recorded as errors
  (`[marshal.go:call]`, `[marshal.go:read]`).
- Behaviour methods promoted from an embedded type are refused, and so are
  nested mixins (`[marshal.go:build]`, `[marshal.go:promotedFrom]`,
  `[marshal.go:nestedMixins]`).
- A field or edge with descriptor errors is dropped
  (`[marshal.go:buildField]`, `[marshal.go:buildEdge]`). So is an index
  whose descriptor fails lowering: bad placement, an `IndexTypes` dialect
  other than postgres, `IndexType` and `IndexTypes` that disagree, or an
  unsafe predicate (`[marshal.go:buildIndex]`, `[sqlschema.go:lowerIndex]`).
- `sqlschema` placement rules are enforced here: index options only on indexes,
  table options only on schemas, defaults only on fields, `NonUniqueFK` only
  on edges (`[sqlschema.go:checkPlacement]`).
- A default or predicate containing `;`, `--` or `/*` outside a string
  literal is refused (`[sqlschema.go:fragmentProblem]`). `DefaultExprs`
  accepts only postgres, mysql, sqlite and sqlite3, which it reads as sqlite
  (`[sqlschema.go:lowerDefault]`).
- `lowerDefault` also refuses `Default` with `DefaultExpr`, an empty
  `DefaultExprs` entry, and a sqlschema default on a field that already has
  a velox mixin's `SchemaDefault` (`[sqlschema.go:lowerDefault]`).
- `lowerSchema` refuses `sqlschema.Schema` without a `Table`
  (`[sqlschema.go:lowerSchema]`).

## Side Effects
- None beyond running the user's schema methods; printing and exit belong to
  the caller (`[marshal.go:Marshal]`).

## Verification
- Run: `go test ./schema/...` (from the repo root)
