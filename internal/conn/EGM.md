# internal/conn

## Overview
The executor layer velox runs rendered statements through. It is internal so
driver packages in this module (`veloxpgx`) can implement it without it being
public API. `internal/engine` is its main consumer.

## Interface
- `Executor` (`Query`, `Exec`, `Begin`) runs rendered statements [conn.go:Executor].
- `Rows`, `Result` (`Affected`, `LastID`, `HasLastID`) and `Tx` (`Commit`, `Rollback`) are what an executor returns [conn.go:Rows] [conn.go:Result] [conn.go:Tx].
- `Adopter.Adopt(*sql.Tx)` runs on a transaction the caller began; `SQL` can, `veloxpgx`'s executor cannot [conn.go:Adopter].
- `SQL`, `NewSQL`, `NewSQLCols` form the `database/sql` executor; `ColumnScanning` reports column-wise scanning [sql.go:SQL] [sql.go:NewSQL].
- `SQL.Begin` and `SQL.BeginOnConn(ctx, opts, Setting)` start transactions; `BeginOnConn` turns on a connection `Setting` (`Read`/`On`/`Off` statements) [sql.go:BeginOnConn] [sql.go:Setting].
- `PgxStdlib(*sql.DB)` detects pgx's stdlib driver; `RowsColumnScanning` reports column-scanning rows [colscan.go:PgxStdlib] [sql.go:RowsColumnScanning].
- `SQLiteTimes(Executor)` wraps an executor so SQLite stores and compares times by instant [sqlitetime.go:SQLiteTimes].

## Invariants
- `NewSQL(nil)` fails every statement and transaction with `errNoDB`, so `velox.Open(d, nil)` only renders [sql.go:NewSQL].
- `PgxStdlib` does not detect a driver that wraps pgx, and returns false for a nil db [colscan.go:PgxStdlib].
- `BeginOnConn` turns the setting off for `BEGIN` and on after it. It restores the setting however the transaction ends, before the connection goes back to the pool [sql.go:BeginOnConn].
- `SQLiteTimes` writes each time argument in `sqliteTimeLayout`, and parses SQLite's text back into times when rows are scanned into time destinations, using pooled slots [sqlitetime.go:SQLiteTimes] [sqlitetime.go:sqliteTimeArgs].
- Its `Begin` refuses an isolation level other than default or serializable. A read-only transaction runs through `BeginOnConn` with `PRAGMA query_only` when the wrapped executor is a `SQL` [sqlitetime.go:Begin].
- Its `Adopt` adopts only when the wrapped executor is an `Adopter` [sqlitetime.go:Adopt].
- `SQL.Exec` reports `Affected = -1`, not an error, when the driver cannot count rows. It sets `HasLastID` only when `LastInsertId` succeeds [sql.go:Exec].
- The types can change in any release: nothing outside the module can name them [conn.go:package doc].

## Side Effects
- Runs SQL through `database/sql`: queries, execs, and BEGIN/COMMIT/ROLLBACK [sql.go:SQL.Query] [sql.go:SQL.Exec] [sql.go:SQL.Begin].
- `BeginOnConn` holds a dedicated pool connection for the whole transaction and runs setting statements on it [sql.go:BeginOnConn].

## Verification
- Run: `go test ./internal/conn/...`
