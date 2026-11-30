# scope

## Overview
Package `scope` confines an entity's rows to a value the context carries (a
tenant, owner or region). The engine has no tenant: a scope is a `Key` the
request sets, read by a mixin's `Policy` and `Hooks` in the application's
schema package (ADR 0029, 0038-0040).

## Interface
- `[scope.go:Key]` `Key[V comparable]`, made with `[scope.go:NewKey]`
  `NewKey[V](name string) *Key[V]`.
- `[scope.go:Key.With]` `With(ctx, v V) context.Context`.
- `[scope.go:Key.From]` `From(ctx) (V, bool)`.
- `[scope.go:Key.Require]` `Require(ctx) (V, error)`, for a policy's `Read`.
- `[scope.go:Key.Match]` `Match(ctx, v any) error`, for a policy's `Insert`.
- `[scope.go:ErrNoScope]`, `[scope.go:ErrMismatch]`.
- Child contract: [`./scopetest/EGM.md`](./scopetest/EGM.md) - checks that a
  scope confines an entity.

## Invariants
- The zero value of `V` counts as no value: `From` returns false and `Require`
  returns `ErrNoScope` wrapped with the key's name (`[scope.go:Key.From]`,
  `[scope.go:Key.Require]`).
- `Match` returns `ErrNoScope` when the context has no value and
  `ErrMismatch` when `v` is another value or not a `V` (`[scope.go:Key.Match]`).
- A later `With` replaces the earlier value (`[scope.go:Key.With]`).
- The scope column must be Immutable and NOT NULL, so no update moves a row and
  every row has a scope (`[scope.go:package doc]`; checked by `scopetest`).
- The entity's own Policy is ANDed with the mixin's, so it cannot lift the
  scope; only `velox.DB.WithoutPolicy` lifts it (`[scope.go:package doc]`).

## Side Effects
- `With` also records the value through `velox.WithScopeValue`, so the batcher
  keeps callers with different values apart (`[scope.go:Key.With]`).

## Verification
- Run: `go test ./scope/...` (from the repo root)
