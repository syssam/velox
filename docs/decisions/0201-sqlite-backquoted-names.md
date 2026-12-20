# 201. SQLite statements quote names in backquotes

Status: accepted, 2026-12-20.

## Context

velox quoted every name in double quotes on PostgreSQL and SQLite, in
backquotes on MySQL. SQLite reads a double-quoted name that names no
column as a string literal: its "double-quoted string" fallback, on in
SQLite's default build and in modernc.org/sqlite, which velox tests.

So a statement against a table without the column, as on a database not
yet migrated, did not fail. `SELECT "missing_col" FROM t` read the text
`missing_col`, and `WHERE "nope" = 'nope'` matched every row. A Count
filtered by a dropped `paid_at` returned 0 with no error.

A driver turns the fallback off with a connection setting
(`SQLITE_DBCONFIG_DQS_DML`; modernc's `_dqs=0`). velox does not open the
connection: `velox.Open` takes the application's `*sql.DB`.

## Decision

On SQLite, velox writes every name in backquotes, as on MySQL: the
engine's statements, and gqlgraph's node lookup ([0149](0149-node-type-lookup-one-statement.md)).
SQLite reads a backquoted name as a name only, so a statement naming a
column the table lacks fails with `no such column`.

PostgreSQL keeps double quotes. `TestMissingColumnFails` checks every
dialect.

## Consequences

- SQLite statements, and so their fingerprints, change. A test that matched
  velox's SQLite SQL text changes with them.
- Raw SQL an application writes (`Expr`, `ExprRaw`, `db.Exec`) is its own:
  velox keeps accepting double-quoted names there.
- The DDL velox's migrations write keeps double quotes. Its names come from
  the model the same plan creates, and a change would alter every
  committed migration file and its checksum.
