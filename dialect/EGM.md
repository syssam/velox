# dialect

## Overview
Package `dialect` names the SQL dialects velox knows, so a schema can key
per-dialect options (for example `field.SchemaType`) by name. It holds only
constants.

## Interface
- `[dialect.go:MySQL]` `"mysql"`, `[dialect.go:Postgres]` `"postgres"`,
  `[dialect.go:SQLite]` `"sqlite"`.
- Child contract: [`./sqlschema/EGM.md`](./sqlschema/EGM.md) - SQL-only
  schema, field, edge and index annotations.

## Invariants
- The names equal the strings `velox.Dialect`'s `String` method returns and are
  the keys of `sqlschema.DefaultExprs` (`[dialect.go:package doc]`).

## Side Effects
- None.

## Verification
- Run: `go test ./dialect/...` (from the repo root)
