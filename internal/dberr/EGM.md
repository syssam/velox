# internal/dberr

## Overview
Reads errors from the drivers velox supports without importing them: pgx,
`go-sql-driver/mysql`, `modernc.org/sqlite` and `mattn/go-sqlite3`. It covers
violated constraints, locks, retryable failures, lost connections, rolled-back
commits and the database's own error code (ADR 0053). Used by
`internal/engine` and the root package.

## Interface
- `Constraint(entity, err) *veloxtype.ConstraintError` reads a violated constraint, or returns nil [dberr.go:Constraint].
- `PgErr` and `PgErrorOf` read a `*pgconn.PgError` through its `SQLState` method [dberr.go:PgErrorOf].
- `PgConnectError` detects a `*pgconn.ConnectError` [dberr.go:PgConnectError]. `PgConnClosed`, `PgTxClosed` and `PgTxCommitRollback` hold pgx's sentinel texts [dberr.go:PgConnClosed].
- `MySQLError` and `SQLiteError` return a driver's code and text [dberr.go:MySQLError] [dberr.go:SQLiteError].
- `DriverCode` returns SQLSTATE, a MySQL error number or a SQLite extended code, as text [dberr.go:DriverCode].
- `Locked` reports a NOWAIT lock failure (55P03 / 3572). `Retryable` reports a serialization failure or deadlock (PostgreSQL 40001/40P01, MySQL 1213), a MySQL lock wait timeout (1205), and SQLite BUSY and LOCKED with their extended codes. `RolledBack` reports that a COMMIT error means nothing committed [dberr.go:Locked] [dberr.go:Retryable] [dberr.go:RolledBack].
- `Walk`, `Is` and the generic `As[T]` walk an error tree nil-safely. `DriverError(err, pkg, name)` and `DriverSentinel(err, text)` match driver types and sentinels [dberr.go:Walk] [dberr.go:As] [dberr.go:DriverError].

## Invariants
- Imports no driver. It recognises errors by method, by type name plus package path, or by text, and tests pin those against the drivers [dberr.go:package doc].
- `Walk` skips nil pointers without unwrapping them and goes on, in `errors.As` order, through `Unwrap() error` and `Unwrap() []error` [dberr.go:Walk].
- `DriverError` matches the package path as well as the type name, so a look-alike type is not taken for the driver's [dberr.go:DriverError].
- In a mixed `errors.Join`, `DriverCode` prefers PostgreSQL, then MySQL, then SQLite [dberr.go:DriverCode].
- `RolledBack` is true only for errors that prove a rollback (for example class 23/40 except 40003, MySQL 1213/3101, SQLite BUSY/LOCKED and any code with low byte CONSTRAINT (19), not only 787). It is also true for every error `Constraint` reads, on any dialect. Any other COMMIT error leaves the outcome unknown [dberr.go:RolledBack].

## Side Effects
- None.

## Verification
- Run: `go test ./internal/dberr/...`
