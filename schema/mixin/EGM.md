# schema/mixin

## Overview
Mixins a schema lists in `Mixin()`: the embeddable no-op `Schema` base and
the `Time`, `CreateTime` and `UpdateTime` mixins that add `created_at` and
`updated_at` with a database `now()` default.

## Interface
- `[mixin.go:Schema]` (no-op `Fields`, `Edges`, `Indexes`, `Annotations`).
- `[mixin.go:CreateTime]` (`created_at`, `Default(time.Now)`, Immutable),
  `[mixin.go:UpdateTime]` (`updated_at`, `Default` and `UpdateDefault`
  `time.Now`), `[mixin.go:Time]` (both).
- Child contract: [`./softdelete/EGM.md`](./softdelete/EGM.md) - soft-delete
  mixin.

## Invariants
- Database defaults are set on the descriptor's `SchemaDefault`: postgres
  `now()`, mysql `CURRENT_TIMESTAMP(6)`, sqlite an `strftime` form matching
  how velox binds times (`[mixin.go:nowDefault]`, `[mixin.go:withNow]`).
- `schema/load` refuses such a field if it also has a `sqlschema` default
  (`[../load/sqlschema.go:lowerDefault]`).
- `Schema` declares no behaviour methods (`[mixin.go:Schema]`).

## Side Effects
- None.

## Verification
- Run: `go test ./schema/...` (from the repo root)
