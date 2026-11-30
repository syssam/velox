# schema/mixin/softdelete

## Overview
A mixin that adds a nullable `deleted_at`, an interceptor that ANDs
`deleted_at IS NULL` into statements, and a delete hook that turns a DELETE
into an UPDATE setting `deleted_at` (and any `Assign` columns). `Skip(ctx)`
bypasses both. It writes through package `untyped` and imports
`internal/engine` for `engine.NamedAssignment`, `engine.Assignment` and
`engine.MarkSoftDelete`.

## Interface
- `[softdelete.go:Column]` = `"deleted_at"`.
- `[softdelete.go:Mixin]` with fields `Assign`, `Reads` and methods
  `Fields`, `Interceptors`, `Hooks`.
- `[softdelete.go:Set]`, `[softdelete.go:By]`, `[softdelete.go:Assigns]`.
- `[softdelete.go:ReadMode]` with `Filtered` (zero) and `Unfiltered`.
- `[softdelete.go:Skip]`, `[softdelete.go:Skipped]`.

## Invariants
- The interceptor allows everything under `Skip`, else filters
  `deleted_at IS NULL`. `Unfiltered` installs no interceptor
  (`[softdelete.go:Mixin.Interceptors]`).
- Under `Skip` the hook calls the next mutator, so the delete is hard
  (`[softdelete.go:Mixin.Hooks]`).
- The delete's affected count is the update's row count
  (`[softdelete.go:Mixin.Hooks]`).
- `softDelete` fails, sending nothing, if the entity lacks `deleted_at`, or if
  `Assign` errors, names an unknown column, sets `deleted_at` or sets a
  primary key (`[softdelete.go:softDelete]`).
- Under `Unfiltered` the update adds `deleted_at IS NULL` itself, so a second
  delete affects 0 rows (`[softdelete.go:softDelete]`).
- The interceptor is not lifted by `WithoutPolicy`, and the entity's own
  delete hooks see only hard deletes (`[softdelete.go:package doc]`).

## Side Effects
- Issues an UPDATE (`deleted_at = now` plus `Assign` columns) in place of the
  DELETE, so ON DELETE CASCADE does not fire (`[softdelete.go:softDelete]`).
- The UPDATE is wrapped in `engine.MarkSoftDelete`, so a recording handle
  (`db.Record`) reports its rows as deletes marked Soft
  (`[softdelete.go:softDelete]`).
- `Skip` records a scope value so batched readers keep callers apart
  (`[softdelete.go:Skip]`).

## Verification
- Run: `go test ./schema/...` (from the repo root)
