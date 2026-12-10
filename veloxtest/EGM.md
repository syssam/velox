# veloxtest

## Overview
Package `veloxtest` opens a test database with the schema's tables made, as
ent's `enttest` does. Tables are planned in the test process from the schema
values (`schema/load.Marshal` then `internal/codegen`) and made with
`migrate.Create`; no go command and no generated package are involved. It also
has test helpers for statement budgets, rolled-back transactions, entity
equality and filter stand-ins.

## Interface
- `[veloxtest.go:Open]` `Open(t testing.TB, driver, dsn string,
  schemas []schema.Interface, opts ...Option) *velox.DB`.
- `[veloxtest.go:Schema]` `Schema(d velox.Dialect, schemas ...schema.Interface)
  (*migrate.Schema, error)`, the tables velox-gen plans.
- `[veloxtest.go:Option]`, `[veloxtest.go:WithOptions]`,
  `[veloxtest.go:WithoutForeignKeys]`.
- `[veloxtest.go:Budget]` and `[veloxtest.go:NoNPlusOne]`, statement budgets
  checked at test cleanup.
- `[create.go:Create]` `Create[E](t, ctx, db, setters...) *E`, a test
  factory that inserts a row with what no setter names filled.
- `[rolledback.go:RolledBack]` runs `fn` in a transaction that always rolls
  back.
- `[equal.go:Equal]` deep equality that ignores the hidden `velox.Source`.
- `[filterentity.go:FilterEntity]` a `velox.FilterEntity` stand-in with the
  given name and columns.

## Invariants
- `Schema` refuses no schemas, a nil schema, and schemas from more than one
  package; model errors are joined as `*codegen.Error`s
  (`[veloxtest.go:Schema]`).
- Planned tables are cached per dialect, foreign-key setting, the schemas'
  import path and schema values (`[veloxtest.go:cached]`).
- `Open`'s DB counts statements (`velox.WithStatementCounting` before the
  caller's options), which `Budget` and `NoNPlusOne` need
  (`[veloxtest.go:open]`).
- `Open`'s DB has a held-wait limit of 5 seconds
  (`velox.WithHeldWaitLimit(heldWaitLimit)` before the caller's options): a
  wait for the connection the test's own Tx or `Iter` loop holds fails with
  `velox.ErrConnHeld`. `WithOptions(velox.WithHeldWaitLimit(0))` turns it off
  (`[veloxtest.go:heldWaitLimit]`).
- `Create` runs `db.Insert` with its defaults, hooks, validators and
  policies. Before the hooks it fills each NOT NULL column that no setter
  names, has no default and holds its zero value; after them, it inserts a
  row for each required to-one relation that nothing set. A setter's value
  is kept, zero or not. It fails the test when the insert fails
  (`[create.go:Create]`).
- On SQLite with an empty or in-memory DSN, each call gets its own file in
  `t.TempDir()`, copied from an image made once per driver and schema key; two
  calls never share a database (`[veloxtest.go:openCopy]`,
  `[veloxtest.go:inMemory]`). A DSN naming a file is opened as given.
- `NoNPlusOne` is `Budget` with `Repeats: 1`: one read shape run twice fails
  the test (`[veloxtest.go:NoNPlusOne]`).
- `RolledBack` fails the test unless the transaction ends with its own
  rollback sentinel (`[rolledback.go:RolledBack]`).
- `Equal` treats a `velox.Source` struct as equal, compares funcs as equal only
  when both are nil, and ends cycles (`[equal.go:equal]`,
  `[equal.go:visited]`).

## Side Effects
- Opens database connections with `velox.Connect` and closes them at test
  cleanup (`[veloxtest.go:open]`).
- Creates tables with `migrate.Create` (`[veloxtest.go:open]`,
  `[veloxtest.go:makeImage]`).
- SQLite: writes a temp image under `os.MkdirTemp("", "veloxtest-")` (then
  removed) and a `velox.db` copy in `t.TempDir()`; sets
  `PRAGMA journal_mode = MEMORY` and `PRAGMA synchronous = OFF`
  (`[veloxtest.go:makeImage]`, `[veloxtest.go:throwaway]`).
- Process-wide caches `built` and `images` (`sync.Map`)
  (`[veloxtest.go:built]`, `[veloxtest.go:images]`).

## Verification
- Run: `go test ./veloxtest/...` (from the repo root)
