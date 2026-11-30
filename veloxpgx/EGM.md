# veloxpgx

## Overview
Package `veloxpgx` runs velox statements on a `pgxpool.Pool` through pgx's
native protocol. It is separate so that applications that do not use it do not
link pgx; `velox.Open` with pgx's stdlib driver reaches the same database
through `database/sql`.

## Interface
- `[veloxpgx.go:Open]` `Open(pool *pgxpool.Pool, opts ...velox.Option)
  *velox.DB`, a PostgreSQL DB.
- `[veloxpgx.go:Conn]` `Conn(pool *pgxpool.Pool) velox.Conn`, for a replica or
  shard.

## Invariants
- A nil pool panics with `veloxpgx: Conn(nil)` (`[veloxpgx.go:Conn]`).
- The returned `Conn` is valid only on a PostgreSQL DB; `Open` of another
  dialect given it panics (`[veloxpgx.go:Conn]` doc).
- Inside a transaction statements run on the `pgx.Tx`, outside it on the pool
  (`[veloxpgx.go:executor]`, `[veloxpgx.go:executor.Begin]`).
- The access mode is sent only for a read-only transaction, so the server's
  `default_transaction_read_only` otherwise stays in force
  (`[veloxpgx.go:txOptions]`).
- `database/sql` isolation levels map to pgx's: Snapshot to RepeatableRead,
  Linearizable to Serializable, default to the server's
  (`[veloxpgx.go:isolation]`).

## Side Effects
- Network I/O to PostgreSQL through the pool: queries, execs, BEGIN, COMMIT and
  ROLLBACK (`[veloxpgx.go:executor]`, `[veloxpgx.go:txControl]`).

## Verification
- Run: `go test ./veloxpgx/...` (from the repo root)
