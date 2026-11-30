# untyped

## Overview
Package `untyped` is velox's API with the entity type erased: a `Table`, its
queries and writes keyed by column and relation indexes, with a row held as a
`*E` in an `any`. Code that treats every entity alike (velox-graphql's runtime,
`schema/mixin/softdelete`'s hook) compiles once against it. It builds the same
statements as the typed API and sends them through the same
`internal/engine`, so hooks, policies, scopes, caps and errors are shared. It is
for generated code and extensions and is outside the 1.0 compatibility promise
(`[untyped.go:package doc]`).

## Interface
- Aliases of engine types: `[untyped.go:Table]`, `[untyped.go:Rows]`,
  `[untyped.go:PredOp]`, `[untyped.go:TableQuery]`, `[untyped.go:Term]`,
  `[untyped.go:TableInsert]`, `[untyped.go:TableUpdate]`,
  `[untyped.go:TableDelete]`, `[untyped.go:DecimalText]`,
  `[untyped.go:TimeText]`.
- Predicate ops `[untyped.go:PredEQ]` ... `PredNotNull`, `PredEqualFold`,
  `PredContainsFold`, `PredJSONHas`, `PredJSONEmpty`.
- Entry points: `[untyped.go:TableOf]`, `[untyped.go:RowsOf]`,
  `[untyped.go:Query]`, `[untyped.go:FromQuery]`, `[untyped.go:Insert]`,
  `[untyped.go:InsertRows]`, `[untyped.go:InsertBulk]`,
  `[untyped.go:Update]`, `[untyped.go:Delete]`, `[untyped.go:Assignments]`.
- Conditions and terms: `[untyped.go:And]`, `Or`, `Not`, `[untyped.go:Col]`,
  `[untyped.go:Calc]`, `[untyped.go:Agg]`, `[untyped.go:Expr]`,
  `[untyped.go:ExprRaw]`, `[untyped.go:SetExpr]`, aggregates `CountAll`,
  `Sum`, `Avg`, `Min`, `Max`, `Count`, `CountDistinct`.
- Ordering and cursors: `[untyped.go:OrderByTerm]`,
  `[untyped.go:OrderValueTerm]`, `[untyped.go:EncodeOrderValue]`,
  `[untyped.go:DecodeOrderValue]`, `[untyped.go:ErrOrderValue]`.
- DB access: `[untyped.go:SourceDB]`, `[untyped.go:QueryDB]`,
  `[untyped.go:MutationTable]`, `[untyped.go:Rewrites]`.

## Invariants
- Compile-time size assertions require `velox.DB`, `velox.Mutation`,
  `velox.Meta[E]` and `velox.Setter[E]` to hold only their engine state, and
  `velox.Query[E]` to hold it first; the package converts pointers with
  `unsafe.Pointer` on that layout (`[untyped.go:var block]`,
  `[untyped.go:engineOf]`). A change to those root types' fields breaks the
  build here.
- A type without a `VeloxMeta()` method is not an entity: the error says to run
  velox-gen (`[untyped.go:metaOf]`). `TableOf` of such a type returns a Table
  whose queries fail with that error (`[untyped.go:TableOf]`).
- `RowsOf` returns nil for rows of another entity, checked by metadata and
  element size; otherwise it shares memory (`[untyped.go:RowsOf]`).
- Each entry point checks its inputs (column index, relation, row entity,
  value type) and fails with an error (`[untyped.go:package doc]`); an
  `InsertBulk` given another DB or Table, a nested bulk, or its own
  `OnConflict` fails (`[untyped.go:InsertBulk]` doc).
- An edge setter's assignment has Column -1, which `TableUpdate` refuses
  (`[untyped.go:Assignments]` doc).
- `SourceDB` never returns a DB with a WithoutPolicy reason
  (`[untyped.go:SourceDB]` doc).

## Side Effects
- `TableOf` builds the entity's metadata on first use, as a typed query does
  (`[untyped.go:TableOf]` doc).
- Statements execute SQL through the engine when run; this package itself adds
  no I/O.

## Verification
- Run: `go test ./untyped/...` (from the repo root)
