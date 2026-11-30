# schema/index

## Overview
A small builder for indexes over fields or edge foreign keys, with `Unique`,
a storage name and annotations. SQL-only options (method, order, operator
classes, partial predicate) come from `dialect/sqlschema` annotations.

## Interface
- `[index.go:Fields]` and `[index.go:Edges]` start a `*Builder`.
- `[index.go:Builder]`: `Fields`, `Edges`, `Unique`, `StorageKey`,
  `Annotations`, `Descriptor`.

## Invariants
- The builder validates nothing itself (`[index.go:Builder]`).
- Enforced by velox-gen: no JSON field in an index unless the index is a
  GIN one, no duplicate index, and no two indexes of one database schema
  with one name. The default name is ent's, and a partial index gets a
  predicate hash (`[index.go:Fields]`, `[index.go:StorageKey]` docs).

## Side Effects
- None. `desc.Caller()` records the declaration site
  (`[index.go:newBuilder]`).

## Verification
- Run: `go test ./schema/...` (from the repo root)
