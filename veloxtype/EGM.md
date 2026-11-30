# veloxtype

## Overview
Package `veloxtype` holds velox's plain data types: dialects, statement kinds
and parts, what a statement or transaction did, the error types velox reports,
and the column metadata generated code writes. The root package re-exports
every name here as an alias (ADR 0021), so `velox.Result` and
`veloxtype.Result` are one type; application code imports the root.

## Interface
- Dialect: `[dialect.go:Dialect]` with `Postgres`, `MySQL`, `SQLite` and
  `String`.
- Statements: `[statement.go:Op]` (`OpSelect`, `OpInsert`, `OpUpdate`,
  `OpDelete`, `OpRawQuery`, `OpRawExec`; `String`, `Raw`, `Reads`),
  `[statement.go:Aggregate]`, `[statement.go:Lock]`,
  `[statement.go:LockWait]`, `[statement.go:AssignOp]`,
  `[statement.go:Assignment]`, `[statement.go:OrderTerm]`,
  `[statement.go:NullsFirst]`/`NullsLast`, `[statement.go:Result]`,
  `[statement.go:Route]`, `[statement.go:RowScope]`, `[statement.go:Tag]`,
  `[statement.go:Caller]`.
- Errors: `[errors.go:ErrDenied]`, `[errors.go:SchemaError]`,
  `[errors.go:ConstraintKind]` (`ConstraintUnique`, `ConstraintForeignKey`,
  `ConstraintNotNull`, `ConstraintCheck`), `[errors.go:ConstraintError]`,
  `[errors.go:PolicyError]`, `[errors.go:ValidationError]`,
  `[errors.go:EdgeError]`.
- Metadata: `[meta.go:ColumnDescriptor]`, `[meta.go:IndexInfo]`.
- Transactions: `[tx.go:Deadlines]`, `[tx.go:TxAround]`, `[tx.go:TxInfo]`,
  `[tx.go:TxRetry]`, `[tx.go:TxOutcome]` (`TxCommit`, `TxRollback`,
  `TxError`).
- Changes: `[change.go:FieldChange]`.

## Invariants
- Types have only exported fields and depend only on each other and the
  standard library (`[doc.go:package doc]`).
- Every `*PolicyError` matches `ErrDenied` through `Is`
  (`[errors.go:PolicyError.Is]`).
- `ConstraintError`, `PolicyError`, `ValidationError` and `EdgeError` unwrap
  to their `Err` (`[errors.go]` `Unwrap` methods).
- `Op.Reads` is true only for `OpSelect` and `OpRawQuery`; raw exec counts as
  a write (`[statement.go:Op.Reads]`).
- `RowScope` fields are strings and bools so values compare with `==`
  (`[statement.go:RowScope]`).
- `ColumnDescriptor.Encode` must return a new slice on each call, and
  `Decode` must neither change nor keep its input
  (`[meta.go:ColumnDescriptor]`).
- A `TxAround` hook must call `next` at most once; a second call returns an
  error without running (`[tx.go:TxAround]`).
- `String` methods return a fixed fallback for unknown values
  (`Dialect(<n>)`, `unknown`) (`[dialect.go:Dialect.String]`,
  `[errors.go:ConstraintKind.String]`, `[tx.go:TxOutcome.String]`).

## Side Effects
- None.

## Verification
- Run: `go test ./veloxtype/...` (from the repo root)
