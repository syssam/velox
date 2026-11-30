# internal/fakeconn

## Overview
An in-memory `conn.Executor` for tests (used by `internal/engine` and
`internal/apitest`). It answers from data the test supplies and records
every statement. No database is involved.

## Interface
- `Exec` is a struct of scripted answers and recorders. Scripted answers: `Rows`, `Cols`, `Results`, `Answer`, `Err`/`Errs`, `RowsErr`/`RowsErrs`, `Affected`/`AffectedBy`, `LastID`, `HasLastID` (what `Exec` returns in `conn.Result.HasLastID`), `AutoIncrement`, `BeginErr`, `CommitErr`, `RollbackErr`. Blocking: `Block`, `BlockErr`, `BlockCommit`, `BlockRollback`. PostgreSQL-style abort: `AbortOnError`. Recorders: `SQL`, `Args`, `Calls`, `Log`, `ArgLog`, `Closed`, `Scanned`, `Deadline`, `Isolation`, `ReadOnly`, `RollbackCtxErr`, `SavepointCtxErr`, `RollbackDeadline` [fakeconn.go:Exec].
- `(*Exec).Query`, `Exec` and `Begin` implement `conn.Executor`. `Begin` returns the same `*Exec` as the transaction's executor [fakeconn.go:Exec.Query] [fakeconn.go:Exec.Begin].
- `ErrAborted` mirrors PostgreSQL 25P02 [fakeconn.go:ErrAborted].

## Invariants
- `Query` answers in this order: `SELECT @@auto_increment_increment` (from `AutoIncrement`, 0 meaning 1), then `Answer`, then `Results`, then `Rows` [fakeconn.go:Exec].
- With `AbortOnError`, after a failed statement in a transaction, everything but ROLLBACK and ROLLBACK TO SAVEPOINT fails with `ErrAborted` [fakeconn.go:Exec].
- A mutex guards it, so queries may run concurrently. Read its fields only when no query is running [fakeconn.go:Exec].

## Side Effects
- Mutates its own fields (logs, counters) on every call [fakeconn.go:Exec.Query].

## Verification
- Run: `go test ./internal/engine/... ./internal/apitest/...` (no tests of its own)
