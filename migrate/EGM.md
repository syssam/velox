# migrate

## Overview

Package `migrate` (`github.com/syssam/velox/migrate`) is velox's migration
planner, differ, linter, renderer and applier, one Go package over
PostgreSQL, MySQL and SQLite. A `Schema` is the database as one dialect sees
it, as plain data that reads and writes as JSON (`schema.json`). Planning is
pure: `Diff` lists changes, `Lint` classifies them, `Blocked` filters them
through `-allow`, and `Render` writes them as SQL scripts. `NewPlan` runs all
four. Applying works on one connection: `Up`, `Status`, `Resolve`, `Inspect`,
`Drift`, `Baseline`, `Create`, `Verify` and `SchemaAt`. A migration directory
holds `velox.json`, `schema.json`, the `NNNN_name.sql` files and `velox.sum`.
`ReadDir` reads one and `Dir.Add` returns the next files of a plan.
`internal/ddl` writes the DDL text (identifiers, literals, type normalising,
helper names). `velox-gen migrate` (in `cmd/velox-gen`) is the CLI over this
package.
The long-form contract, with every `*Error` Code, is the package doc in
[doc.go](./doc.go).

File map (no subdirectories hold code; `testdata/` holds goldens):

| Area | Files |
| --- | --- |
| Model, JSON, changes, errors | `model.go`, `json.go`, `change.go`, `errors.go`, `doc.go` |
| Planning (pure) | `diff.go`, `diff_match.go`, `diff_order.go`, `diff_expr.go`, `lint.go`, `plan.go`, `predicate.go` |
| Rendering (pure) | `render.go`, `render_postgres.go`, `render_postgres_enum.go`, `render_mysql.go`, `render_sqlite.go` |
| Directory and files | `dir.go`, `file.go`, `split.go`, `lintfile.go`, `rebase.go` |
| Inspection and drift | `inspect.go`, `inspect_postgres.go`, `inspect_mysql.go`, `inspect_sqlite.go`, `inspect_sqlite_create.go`, `drift.go`, `baseline.go` |
| Applying | `runner.go`, `session.go`, `stepwise.go`, `history.go`, `resolve.go`, `resolve_check.go`, `verify.go`, `create.go` |
| Run-time loss guards (used by `Up`) | `guard.go`, `guard_stated.go`, `guard_recreate.go`, `guard_index.go` |

## Interface

Model and planning (no database):

- `Schema{Dialect, Tables, Enums}` and its methods `Table(ref)`, `Equal`,
  `WithoutForeignKeys`, `MarshalJSON` and `UnmarshalJSON`. Also `TableRef`,
  `ColumnRef`, `Table` (with `Ref()`), `Column`, `Index`, `ForeignKey`,
  `Check` and `Enum`. An `Index` has `Columns`, `Unique`, `Where`,
  `Method`, `Desc`, `OpClass` and `Constraint` [model.go:Schema]
  [model.go:Index] [json.go:MarshalJSON]
- `Change` interface `{Kind() Kind; Target() TableRef; String() string}`.
  It is sealed: the concrete changes (`createTable`, `alterEnum` and the
  rest) are unexported. `Kind` is a string type, e.g. `"add-column"`
  [change.go:Change] [change.go:Kind]
- `DiffOptions{RenameTables, RenameColumns}` and `Diff(from, to, opts)
  ([]Change, error)` [change.go:DiffOptions] [diff.go:Diff]
- `Class` (`Safe`, `Review`, `Destructive`), `Finding`,
  `Allow{Code, Target}`, `ParseAllow(s)`, `Blocked(findings, allow)` and
  `Lint(from, changes)` [lint.go:Class] [lint.go:Lint]
- `RenderOptions{LockTimeout, Allow}`. `ScriptKind` (`ScriptMain`,
  `ScriptEnum`, `ScriptOnline`), `Script`, `Statement` and `Directives`.
  `Render(from, to, changes, opts) ([]Script, error)`
  [render.go:Render] [render.go:ScriptKind]
- `PlanOptions{Diff, Allow, LockTimeout}`, `Plan{Changes, Findings,
  Scripts}` and `NewPlan(from, to, opts)` [plan.go:NewPlan]

Directory and files (no database):

- `Config{Dialect, Table, LockTimeout, NoForeignKeys}` is velox.json.
  `Dir{Config, Files, Snapshot}`, `NewDir(Config)`, `ReadDir(fs.FS)` and
  `Sum(fs.FS)` [dir.go:Config] [dir.go:ReadDir] [dir.go:Sum]
- `(*Dir).Add(name, *Plan, *Schema) (map[string][]byte, error)` returns
  files by path and writes nothing. `(*Dir).PathOf(version, name)`
  [dir.go:Dir.Add]
- `File`, `ParseFile(dialect, path, data)` and `LintFile(dialect, File)`
  [file.go:ParseFile] [lintfile.go:LintFile]
- `Rebase(fsys, paths, to)` moves a branch's files past the others and
  returns the new directory plus an old-to-new path map [rebase.go:Rebase]

Database (each takes a `*sql.DB`):

- `Up(ctx, db, dir, opts...) (*Report, error)` and
  `Status(ctx, db, dir, opts...) (*State, error)`. Also `Applied`, `Report`
  and `State` [runner.go:Up] [runner.go:Status]
- `Option` values: `WithTarget`, `WithResume`, `WithBaseline`,
  `WithDryRun`, `WithLockWait`, `WithLogger` and `WithNotes`
  [runner.go:Option]. `WithStatements` [resolve.go:WithStatements].
  `WithForce` and `WithScratch` [resolve_check.go:WithForce]
- `Resolution` (`ResolveApplied`, `ResolveUndone`, `ResolveStatements`,
  `ResolveAdopted`, `ResolveForgotten`). `Resolve(ctx, db, dir, version, r,
  opts...)` and `History(ctx, db, dir)` [resolve.go:Resolve]
- `Inspect(ctx, db, dialect, tables)`, `Drift(ctx, db, snapshot)
  (*DriftReport, error)`, `DriftReport{Changes, Warnings}` and
  `Warning{Object, Message}` [inspect.go:Inspect] [drift.go:DriftReport]
- `Baseline(ctx, db, want) (*Schema, []Warning, error)`,
  `Create(ctx, db, schema)`, `Verify(ctx, db, dir)` and
  `SchemaAt(ctx, scratch, dir, version)` [baseline.go:Baseline]
  [create.go:Create] [verify.go:Verify] [resolve_check.go:SchemaAt]

Errors:

- `*Error{Pos, Object, Code, Reason}`: `Code` is machine-readable, and
  doc.go lists every code. Also `*BlockedError`, `*SumError`,
  `*ChecksumError`, `*DirtyError` and the sentinel `ErrLockWait`
  [errors.go:Error] [errors.go:ErrLockWait]

## Invariants

Purity and model:

- `Diff`, `Lint`, `Render`, `NewPlan`, `ParseFile`, `LintFile`, `Dir.Add`
  and `Rebase` open no connection. No function writes through a `*Schema`
  it is given: the planners work on clones [doc.go:package doc]
  [diff.go:Diff] [render.go:Render]
- `validate` refuses a duplicate table, enum, column, named index or named
  constraint with Code `"schema"`. It also refuses a name over PostgreSQL's
  63 bytes or MySQL's 64 characters, and an `Index.Constraint` outside
  PostgreSQL or on an index that is not unique or is partial
  [model.go:validate] [model.go:longName]
- `validate` also refuses index options with Code `"schema"`: a `Method`
  outside PostgreSQL or unknown to it, `Desc` or `OpClass` off PostgreSQL,
  `Desc` on a non-btree index, and a unique index that is not btree. A
  schema of an unknown dialect is Code `"dialect"`
  [model.go:validIndexOptions] [model.go:validate]
- `Schema.Equal` ignores `Pos` and column order. It treats nil and empty
  slices alike. Diff and Equal do not compare `Index.Constraint`, but
  Render reads it to choose the statement [model.go:Equal] [model.go:Index]
- The JSON snapshot is at version 1. UnmarshalJSON refuses malformed JSON
  (`"json"`), another version (`"version"`), an unknown dialect and
  duplicates. It assigns `*s` only when validation passes
  [json.go:snapshotVersion] [json.go:UnmarshalJSON]

Diff:

- Changes come back in run order, in fixed steps: drops of keys, checks
  and indexes; renames; enum creates and alters; table creates (referenced
  tables first); column adds and alters; column drops; index, check and FK
  adds; other index drops; table drops (children first) and enum swaps
  [diff.go:differ.changes] [diff_order.go:createTables]
- Diff never guesses a table or column rename. Those come only from
  `DiffOptions`, and a bad request is Code `"rename"`. Indexes, FKs,
  checks and enums pair by name, else by definition, and a definition
  match becomes a rename [diff_match.go:renameTables] [diff.go:pair]
- A requested column rename also renames the column in the table's index
  predicates and, except on MySQL, its check expressions, by reading
  identifiers and not the grammar. It leaves a word before `(` and a word
  after `::` (a type) alone, but renames a keyword spelled like the column,
  such as `year` in `EXTRACT(year FROM …)`; a miss makes the rename a drop
  and an add, never wrong SQL [diff_expr.go:renameIdent]
  [diff_expr.go:castAt] [diff_match.go:renameColumns]
- Diff refuses a primary-key change with Code `"primary-key"`. Only
  `Drift` emits `alter-primary-key`, and `Render` refuses it, so a primary
  key is changed by hand [diff_match.go:primaryKeys]
  [drift.go:drifter.primaryKey]
- MySQL refuses to drop a key's last index, so Diff drops such an FK early
  and adds it back after the index work [diff.go:keepKeysIndexed]

Lint and allow:

- Lint emits these destructive codes: `drop-table`, `drop-column`,
  `alter-type`, `set-not-null`, `add-required-column`, `add-unique`,
  `drop-enum-value`, `reorder-enum` and `convert-collation`. LintFile adds
  `delete-rows`, `update-rows` and the `drop-schema`/`database`/`domain`/
  `type`/`collation`/`partition` codes. `unmodeled-loss` belongs to Up.
  Only these codes, plus the review code `unindexed-fk`, may be allowed
  [lint.go:destructive] [lint.go:allowedReviews]
- `ParseAllow` reads `code` or `code=target` items joined by commas, with
  commas inside parentheses kept. An unknown code or an empty target is
  Code `"allow"` [lint.go:ParseAllow]
- `NewPlan` returns a `*BlockedError` and no Plan when a destructive
  finding has no matching Allow [plan.go:NewPlan]

Render:

- PostgreSQL gives up to three scripts, in run order. The enum script
  (`ADD VALUE IF NOT EXISTS`) runs without a transaction. The main script
  runs in a transaction. The online script runs without a transaction and
  holds `CONCURRENTLY` index builds, `NOT VALID` plus `VALIDATE`, and
  check-based `SET NOT NULL`. Empty scripts are omitted
  [render_postgres.go:postgresScripts]
- An index replaced under the same name on PostgreSQL is built beside the
  old one, so a UNIQUE always holds [render_postgres.go:buildBeside]
- MySQL gives one script, with each statement its own unit. Index changes
  are grouped as `ALGORITHM=INPLACE, LOCK=NONE`. A rename of the primary
  key is Code `"render"` [render_mysql.go:mysqlIndexes]
  [render_mysql.go:mysqlKeyRenames]
- SQLite gives one script in a transaction. A table is rebuilt (CREATE
  new, INSERT…SELECT, DROP, RENAME) once, at its last change, with
  `-- velox:foreign-keys off` [render_sqlite.go:rebuild]
- Render records the attributes a rebuild or retype removes as
  `-- velox:drops` lines, and Up checks them against the database.
  On PostgreSQL and MySQL it also records each attribute that differs on an
  index dropped and remade under the same name. On PostgreSQL it records an
  index dropped and not remade, so that a bare `DROP INDEX` names its table
  [render.go:dropLines]
- An array column of an enum type blocks an enum swap with Code
  `"render"` [render_postgres_enum.go:enumArrays]

Directory:

- velox.json is read strictly. A duplicate, null or unknown key is
  refused, `version` must be 1, and `dialect` is postgres, mysql or sqlite.
  The table defaults to `velox_migrations` and the per-statement lock
  timeout to 5s. All of these are Code `"config"`
  [dir.go:parseConfig] [dir.go:defaultTable]
- velox.json's `table` must be an identifier of at most 63 bytes, and
  `lock_timeout` must not be negative. The key `foreign_keys` defaults to
  true, and `false` sets `Config.NoForeignKeys` [dir.go:Config.check]
  [dir.go:maxTableName] [dir.go:Config]
- `velox.sum` hashes the top-level `*.sql` files, `schema.json` and
  `velox.json`, read with CRLF as LF and with a BOM dropped. ReadDir checks
  it first and returns `*SumError` when it is missing or does not match
  [dir.go:sumText] [dir.go:ReadDir]
- File names match `^([0-9]{4,})_([a-z0-9_]+)\.sql$`. `Dir.Add` takes names
  of at most 40 bytes and numbers versions last+1 upward. It adds the
  suffix `_enum` or `_online` for the extra PostgreSQL scripts
  [file.go:parseFileName] [dir.go:maxName] [dir.go:Dir.Add]
- `File.Sum`, the history checksum, leaves out the `allow` and `drops`
  directive lines [file.go:historySum]
- A directive line is `-- velox:<word>`. Besides the `statement` markers
  below, the words are `no-transaction`, `foreign-keys`, `lock-timeout`,
  `allow`, `drops` and `unit`; any other word is refused. Only `unit` may
  come after a statement. Only `allow` and `drops` may repeat. All of these
  are Code `"file"` [file.go:fileParse.directive]
- The splitter ends a statement at `;` only outside quotes, comments and
  dollar quotes. Triggers, MySQL routines and events, and `BEGIN … END`
  blocks (SQLite and MySQL) are refused. So are `BEGIN ATOMIC` bodies and
  psql meta-commands (PostgreSQL). Such a statement runs only between
  `-- velox:statement begin` and `end` lines. All of these are Code
  `"file"` [split.go:splitter.refusal] [split.go:splitter.block]

Applying:

- The minimum servers are PostgreSQL 14, MySQL 8.4 and SQLite 3.35.
  MariaDB is refused. On PostgreSQL `standard_conforming_strings` must be
  on. A SQLite database in memory is refused unless it is shared. All of
  these are Code `"session"` [session.go:checkVersion]
  [session.go:session.lasting]
- A PostgreSQL session with no current schema and a MySQL connection with
  no database are refused with Code `"session"` [session.go:session.check]
- A MySQL session whose `sql_mode` holds `NO_BACKSLASH_ESCAPES` or
  `ANSI_QUOTES` is refused with Code `"session"` when a file holds a literal
  that the mode would read otherwise. The check runs before the first file
  and again after each `reset` [session.go:session.checkModes]
  [session.go:session.reset]
- Up holds a migration lock. PostgreSQL polls `pg_try_advisory_lock`
  keyed by SHA-256 of `schema.table`. MySQL uses `GET_LOCK` on
  `velox_migrate_<hex>`. SQLite uses `BEGIN IMMEDIATE`. The default wait
  is 5 minutes, and a lock still held after the wait is `ErrLockWait`
  [session.go:session.lock] [runner.go:defaultLockWait]
- A PostgreSQL or SQLite file runs in one transaction together with its
  history row. A MySQL file, or a PostgreSQL `no-transaction` file, runs
  one unit at a time, and the row counts the completed units. A failure
  leaves the version dirty (`*DirtyError`), which stops later runs until
  `WithResume` or `Resolve` [runner.go:applyTx]
  [stepwise.go:applyStepwise]
- History is linear. A pending file below the highest applied version is
  Code `"history"`. An applied file that was edited or removed is
  `*ChecksumError`. One exception: when the directory's first file is
  named `baseline`, an applied row below its version may lack its file.
  When the database is ahead of the directory, Up applies nothing and
  returns `Report.Ahead` [runner.go:State.check] [runner.go:squashedBelow]
  [runner.go:up]
- MySQL can refuse a file's first statement with nothing changed. Up then
  deletes the row and returns Code `"retry"` [stepwise.go:notRecorded]
- Before a file runs, the guards read the live database and refuse a loss
  the file does not state, with Code `"unmodeled"`. Losses include an
  uncopied column in a SQLite rebuild, a MySQL MODIFY or PostgreSQL ALTER
  TYPE that drops an attribute, and a view or trigger that a rename
  breaks. `-- velox:allow unmodeled-loss` or a `velox:drops` line accepts
  the loss [guard.go:lossError] [guard_recreate.go:checkRecreates]
  [guard_index.go:remade]
- Up refuses `CONCURRENTLY` on a partitioned PostgreSQL table, and
  `ALGORITHM=INPLACE` or `LOCK=NONE` on MyISAM, with Code `"unsupported"`
  [guard_index.go:partitionedCreate] [guard_index.go:myisamOnline]
- Resolve marks a version applied or adopted only when the database
  matches what the directory says. Otherwise it returns Code `"drift"` or
  `"unverified"`. `WithForce(reason)` overrides the check and records
  `forced: <reason>` [resolve_check.go:checkClaim]
- Create never alters a table and writes no history. It refuses a
  database that holds part of the schema with Code `"create"`
  [create.go:Create]

## Side Effects

- Every database entry point takes one connection (`db.Conn`) and
  discards it afterwards rather than returning it to the pool, because
  session settings change. The one exception is Create on a SQLite pool of
  one connection in memory. Verify uses three connections in turn
  [session.go:session.close] [inspect.go:inspectWith] [doc.go:package doc]
- Session settings: PostgreSQL and MySQL run in UTC. MySQL adds
  `STRICT_ALL_TABLES` and restores it afterwards. Between files, `reset`
  puts back PostgreSQL settings and role, and MySQL's database and
  sql_mode. SQLite's `busy_timeout` is set and then restored
  [session.go:session.utc] [session.go:session.strict]
  [session.go:session.reset]
- DDL and DML: Up and Verify run the files' SQL. Create runs the rendered
  DDL. The history table (`velox_migrations` by default) is created with
  `CREATE TABLE IF NOT EXISTS` and gets one row per file, updated per unit
  for stepwise files [history.go:createHistory] [history.go:record]
  [stepwise.go:recordUnit]
- Resolve UPDATEs, DELETEs or INSERTs history rows under the lock. It
  INSERTs a row when `ResolveApplied` names a version not yet in the
  history [resolve.go:session.resolve] [resolve.go:session.markPending]
  [history.go:session.record]
- When the session connection is lost, a dirty row's error may be written
  through another pool connection [stepwise.go:persist]
- Inspect, Drift and Baseline only read catalogs, inside a read-only
  transaction. SQLite probes for a shared memory database with the table
  `velox_migrate_memory_probe` [inspect.go:inspectPostgresConn]
  [session.go:probeTable]
- On SQLite, a rebuild guard finds the views and triggers that a RENAME
  breaks. It runs `SAVEPOINT velox_migrate_dependents` and
  `ALTER TABLE … RENAME TO velox_migrate_probe`, then rolls the savepoint
  back [guard.go:dependents]
- Temporary files: a SQLite dry run (`VACUUM INTO`) and Resolve's SQLite
  scratch database live in an `os.MkdirTemp` directory that is removed
  afterwards [runner.go:upCopy] [resolve_check.go:tempSQLite]
- `Dir.Add` and `Rebase` write no files. They return path-to-bytes maps
  for the caller (velox-gen) to write [dir.go:Dir.Add] [rebase.go:Rebase]
- Logging happens only through `WithLogger` (slog: applied, baselined,
  resolved, warnings for notes, an Info line when the database is ahead of
  the directory, and an Error line when a dirty version's error cannot be
  recorded). Notes also go to the `WithNotes` callback
  [runner.go:WithLogger] [runner.go:options.notify] [runner.go:up]
  [stepwise.go:recordError]

## Verification

- Run: `go test ./migrate/...` from the repo root. PostgreSQL and MySQL
  tests skip without `VELOX_TEST_POSTGRES`, `VELOX_TEST_MYSQL` and
  `VELOX_TEST_MYSQL_ADMIN`; SQLite always runs.
- Goldens: `go test ./migrate -update`, then read the diff.
