# sqlschema

## Overview
Package `sqlschema` holds the schema annotations that only a SQL database
reads: a table's name, schema, collation and CHECKs; an index's access method,
order, operator classes and partial predicate; a column's DEFAULT as SQL text;
and an edge's non-unique foreign key. The portable builders in `schema/field`,
`schema/edge` and `schema/index` stay backend-neutral; SQL-only options live
here (ADR 0075).

## Interface
- `[annotation.go:AnnotationName]` `"sql"` and
  `[annotation.go:IndexAnnotationName]` `"sqlindex"`.
- `[annotation.go:Annotation]` with fields `Table`, `Schema`, `Collation`,
  `Checks`, `Default`, `DefaultExpr`, `DefaultExprs`, `NonUniqueFK`; methods
  `Name` and `Merge(schema.Annotation) schema.Annotation`.
- Schema options: `[annotation.go:Table]`, `[annotation.go:SchemaTable]`,
  `[annotation.go:Schema]`, `[annotation.go:Collation]`,
  `[annotation.go:Checks]`.
- Field options: `[annotation.go:Default]`, `[annotation.go:DefaultExpr]`,
  `[annotation.go:DefaultExprs]`. Edge option: `[annotation.go:NonUniqueFK]`.
- `[annotation.go:IndexAnnotation]` with fields `Type`, `Types`, `Where`,
  `Desc`, `DescColumns`, `OpClass`, `OpClassColumns`; methods `Name`, `Merge`.
- Index options: `[annotation.go:IndexType]`, `[annotation.go:IndexTypes]`,
  `[annotation.go:IndexWhere]`, `[annotation.go:Desc]`,
  `[annotation.go:DescColumns]`, `[annotation.go:OpClass]`,
  `[annotation.go:OpClassColumn]`.

## Invariants
- `Merge` returns a copy: a later non-zero string field wins, maps are combined
  with the later entries winning, and booleans are ORed; neither input is
  changed (`[annotation.go:Annotation.Merge]`,
  `[annotation.go:IndexAnnotation.Merge]`, `[annotation.go:mergeMaps]`).
- `Merge` with a value of another type, or a nil pointer, returns the receiver
  unchanged (`[annotation.go:Annotation.Merge]`).
- Constructors that take a map clone it (`[annotation.go:Checks]`,
  `[annotation.go:DefaultExprs]`, `[annotation.go:IndexTypes]`).
- Placement and dialect rules are enforced by velox-gen, not here: an option on
  the wrong element kind, and index options other than on PostgreSQL, are
  refused (`[annotation.go:package doc]`).

## Side Effects
- None. The package builds values only.

## Verification
- Run: `go test ./dialect/...` (from the repo root)
