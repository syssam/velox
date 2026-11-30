# scopetest

## Overview
Package `scopetest` checks, against a live database, that a tenancy mixin's
Policy and Hooks are both bound to an entity and confine it as package `scope`
describes. It works through package `untyped`, so it needs no generated types
beyond the entity `E`.

## Interface
- `[scopetest.go:Check]` `Check[E any, V comparable](ctx, db *velox.DB,
  key *scope.Key[V], column string, a, b V, row func() *E) error`.
- `[scopetest.go:Isolates]` the same arguments after a `testing.TB`; calls
  `t.Fatal` with `Check`'s error.

## Invariants
- `Check` returns the first failing check, in this order (`[scopetest.go:Check]`):
  the column exists, is Immutable, is not nullable and has Go type `V`; an
  insert under `a` with a zero column succeeds and fills `a`; `a` sees one more
  row and `b` sees none of `a`'s; a delete under `b` of `a`'s rows affects 0;
  a read and an insert with no value fail with `scope.ErrNoScope`; an insert
  under `a` of a row set to `b` fails with `scope.ErrMismatch`.
- A panic during the checks is recovered and returned as an error
  (`[scopetest.go:Check]`).
- `ctx` must carry no value of `key`; `a` and `b` must be values no other test
  uses (`[scopetest.go:Check]` doc).

## Side Effects
- Inserts rows through `untyped.Insert`; the first inserted row stays in the
  table (`[scopetest.go:Check]`). Run it on a test database.

## Verification
- Run: `go test ./scope/...` (from the repo root)
