# 26. Up refuses to lose what a file does not say it loses

Status: accepted, 2026-11-01.

## Context

A plan is made from two schemas and no database, so it writes only what the
snapshot holds. Several statements it writes replace a whole definition:

- A SQLite rebuild makes a new table from the snapshot, copies the rows and drops
  the old one. A column added by hand or by another branch, a `UNIQUE`, a check, a
  foreign key's action, `AUTOINCREMENT`, a default, a unique expression index, a
  trigger, `COLLATE NOCASE`, `STRICT` and `WITHOUT ROWID` went with it. The plan
  said only `sqlite-rebuild`, `Up` succeeded, and `Drift` then reported nothing,
  since the thing was gone. The rowids of a table keyed otherwise were renumbered,
  which corrupts external-content FTS5.
- A MySQL `MODIFY COLUMN` replaces the column from the snapshot, on a change of the
  comment too. `ON UPDATE CURRENT_TIMESTAMP`, a collation other than the table's,
  `INVISIBLE` and a generation went with it; so did what the model does hold, when
  the database differed: a comment-only plan turned a hand `decimal(12,4)` 12.3456
  into 12.35 and a hand `NOT NULL` into `NULL`, a widening lost a hand default and
  comment, and an id's retype lost `AUTO_INCREMENT`.
- A PostgreSQL `ALTER COLUMN TYPE` takes the new type's collation, storage and
  compression, so widening a `COLLATE "C"` column lost it; and the plan's retype
  drops the snapshot's default and sets it after, which replaced a hand 42 with 1.
- An index plan drops and makes an index from the model. The `DROP INDEX
  CONCURRENTLY IF EXISTS` of an add-index plan, there to clear a failed build,
  removed a hand `UNIQUE (lower(a)) WHERE`, and a change lost an operator class,
  `INCLUDE`, fillfactor, or on MySQL `UNIQUE`, a prefix or `DESC`.
- MySQL's `RENAME COLUMN` and `RENAME TABLE` run past a view, which then fails 1356,
  and a trigger, whose `INSERT` then fails 1054. A SQLite `-allow drop-table` left
  another table's trigger and a view naming the table, and so broke later writes and
  the next rebuild. MySQL's `DROP COLUMN` shrank a hand `UNIQUE (a, b)` to `UNIQUE (a)`.
- A retype of a foreign key's column drops the key and adds it from the model, so
  `ON UPDATE` and `DEFERRABLE` went on PostgreSQL and MySQL.
- A SQLite `DROP TABLE` with foreign keys on deletes the rows of tables that
  reference it, modeled or not. Under `-allow drop-table` that took an unmodeled
  child's rows; a rebuild whose `foreign-keys off` was taken out took every child's,
  and `Up` returned nil.
- MySQL without a strict `sql_mode` cuts a string, turns a NULL into `''` and clamps
  a number, and reports success.

A view that uses a rebuilt table, or another table's trigger that does, made the
rebuild's `RENAME` fail: a plan that could never run.

## Decision

One idea, not a list of cases. Only the database knows what it holds, so the check
is at apply time, in `Up`, and so in `velox-gen migrate apply`. Before a file's
statements take effect `Up` reads what the database holds for the tables they
replace and compares it with the file's change list. What would go and is not
accounted for is a refusal, an `*Error` of Code `unmodeled`, that names each object
and says what to do.

The change list is what the file says: its statements, `-- velox:drops <target>`
lines, and `-- velox:allow unmodeled-loss [<object>]`. A plan writes `drops`, on every
dialect, for what it changes by design, by the attribute where it can (`t.t_n`,
`t.(s)`, `t.s:default`, `t.n:not-null`, `t.c:type`, `t.c:comment`, `t.id:identity`,
`c.c_fk:on-delete`, `t.x:columns`), so an ordinary migration needs no directive and a
hand-added thing of another attribute is still seen. `t.c` accepts each of `t.c:…`.
`-allow unmodeled-loss=<object>` writes the directive at plan time. The history's
checksum leaves `allow` and `drops` lines out, so adding one strands no environment
that already applied the file; `velox.sum` covers the whole file, so `migrate hash`
follows the edit.

- SQLite. A rebuild is recognised by its statements, so it survives a hand edit: a
  `CREATE TABLE` of a temporary name and `ALTER TABLE` of it `RENAME TO t`, the name
  being `ddl.Rebuild(t)` or the file also having `DROP TABLE t`. Ahead of it `Up`
  reads `t`: its columns, definition and notes, Inspect's "the model cannot hold"
  warnings, to which triggers and `ON CONFLICT` are added. After the file's last
  statement, still in the transaction, it reads `t` again. A column the `INSERT`'s
  `SELECT` list does not read is a loss; so is a column's type, `NOT NULL`, default
  or `AUTOINCREMENT`, an index, a foreign key, a check, the primary key or a note
  that is gone, with the `INSERT`'s renames followed. What the file makes again is no
  loss. What is over a dropped column goes with it. Refusing rolls the file back.
- A view or another table's trigger that uses `t` is refused ahead of the rebuild.
  SQLite says which itself: a rename of `t` in a savepoint rewrites its uses, and
  only them, so a column named `t` of another table is not one. If that rename fails,
  on a view already broken, the text is read, which errs towards refusing.
- A `DROP TABLE` of a table others reference is refused, naming each child the file
  has not dropped at that point, unless a directive accepts that child. With foreign
  keys on the drop deletes the rows at once, so a child rebuilt later copies nothing
  and does not count; with them off, a rebuild that lets go of the key accounts for
  it. `LintFile` also flags a rebuild without `foreign-keys off`, as a plan always
  writes it.
- A SQLite `DROP TABLE` that leaves a view or another table's trigger naming the table
  is refused, naming each, unless the file drops it, makes the table again or a
  directive accepts it. So is a primary key `DESC`: `INTEGER PRIMARY KEY DESC` is no
  rowid alias, so a rebuild renumbers, and `PRIMARY KEY (id DESC)` loses the order.
- A rebuild copies the rowid of a table whose key is not its rowid, under whichever
  of `rowid`, `_rowid_`, `oid` no column takes. A `WITHOUT ROWID` table has none, and
  `Up` refuses until the name leaves the `INSERT`.
- MySQL and PostgreSQL. DDL does not always roll back, so `Up` walks the file before
  it starts, before any history row, following a statement's case, qualified names,
  `USE`, `RENAME`, `CHANGE` and `SET SCHEMA` back to what the database holds, and
  skipping columns and tables the file made. A `MODIFY`, `CHANGE`, `CONVERT TO` or
  `ALTER COLUMN TYPE` of a column with such an attribute must write it (`ON UPDATE`,
  `COLLATE`, `INVISIBLE` or `VISIBLE`, `AS`). A constraint with one (`ON UPDATE`,
  `DEFERRABLE`, `MATCH`, `EXCLUDE`, `NOT ENFORCED`) that is dropped and added again,
  in the file or a later pending one, must write it where it is added; dropped and
  not added again is the file's own change. A statement or action it cannot read
  (`EXECUTE`, `CALL`, `DO`, `SET search_path`, an unknown `ALTER` action) is refused
  on a table, or for `EXECUTE` and the like a database, with such an attribute.
  Every pending file counts as later, past `-to` too: a key dropped under `-to` and
  added again beyond it is refused at the drop. An unqualified PostgreSQL name is
  resolved as the server does, by `to_regclass`, so with `search_path=app,public` a
  `t` in `public` is read there.
- What a statement writes is compared with what the database holds, attribute by
  attribute. A MySQL `MODIFY` or `CHANGE` states the whole column, so its type,
  nullability, default, comment and `AUTO_INCREMENT` are each compared, spellings of
  one value apart, as drift reads them; what differs needs `t.c:type`, `t.c:not-null`,
  `t.c:default`, `t.c:comment` or `t.c:identity`. A hand `MODIFY` that means to change
  the type says so with the same line, which is the price of telling it from a stale
  plan. A PostgreSQL `ALTER COLUMN TYPE` states the type and nothing else, so a hand
  file's needs no line; a default that its statement drops or sets is compared, under
  `t.c:default`. A storage or compression must be set again by a statement of the file.
- A plan's attribute line records what the plan expects: `-- velox:drops
  "t.c:type=int"`, and `:default=`, `:comment=`, `:not-null=`, `:identity=`, and an
  index's `:columns=`, `:unique=`, `:where=`. `Up` compares it with what is there, on
  MySQL and on PostgreSQL's retype too, and refuses another value, naming both: a plan
  of `int` to `bigint` over a hand `numeric(12,4)` would have cut the fraction, printed
  as a widening. A line with no value stays an acceptance, for a human to write. These
  lines are outside the history's checksum, like all of `velox:drops` and `velox:allow`.
- An index dropped and made again under one name, here or in a later pending file, is
  compared with the statement that makes it: `unique`, `columns`, `where`, `method`,
  `key-options` (operator class, collation, `DESC`, prefix), `include`, `with`,
  `tablespace`, `comment`, `nulls`, `invisible`, as `t.x:<attr>`. So an add-index
  plan's `DROP INDEX CONCURRENTLY IF EXISTS` goes through for an invalid index or one
  of the plan's shape, and a valid other one is refused.
- MySQL's `RENAME COLUMN`, `CHANGE` to another name, `DROP COLUMN`, `RENAME TABLE` and
  `DROP TABLE` read the database's views and triggers as words. One that names the
  table and the column, or a trigger of the table that names the column, is refused
  by its name unless the file drops or remakes it or a directive accepts it. A table's
  own trigger moves and goes with it. `DROP COLUMN` of a column of a `UNIQUE`
  multi-column index is refused as `t.x`, which `-allow drop-column` does not cover,
  unless the file drops the index or all its columns go. A plain index only serves
  other queries: it is let through, with a note.
- PostgreSQL's `RENAME COLUMN`, `DROP COLUMN`, `RENAME TO`, `SET SCHEMA` and `DROP
  TABLE` read as words the bodies of the PL/pgSQL functions of the database's
  triggers, which PostgreSQL does not read until one fires, so every write to the
  trigger's table would fail after. One of a trigger on the table that names the
  column, or of a trigger on another table that names the table (and the column, for a
  column's change), is refused by the function's name, unless the file replaces it or
  drops it or the trigger, or a directive accepts it. A table's own triggers go with
  its `DROP TABLE`.
- What the server refuses with a file under way, its earlier statements kept, is
  refused first, as Code `unsupported`: `CONCURRENTLY` on a PostgreSQL partitioned table
  or index, and on a MyISAM table `ALGORITHM=INPLACE` or `LOCK=NONE` on anything but a
  rename or a default, the set a run against MySQL 8.4 showed it takes.
- A plan cannot read a collation, so widening a collated PostgreSQL column stays
  written without it, and this guard refuses it until the file writes it.
- MySQL's `Up` adds `STRICT_ALL_TABLES` to its own session's `sql_mode` when it is
  missing, and gives the connection its mode back. A server setting does not change.
- `-- velox:allow unmodeled-loss` does not cover a view or a trigger that blocks the
  rename, as SQLite refuses that anyway: the file drops and remakes the view; a
  trigger, which a file cannot hold, is handled by hand.
- A column dropped under `-allow drop-column` takes what it has with it.

The checks of a pending file run when `Up` reaches it, as an earlier pending file
may add or remove the object. Files before it stay applied.

`migrate drift` cannot do this job: the directory holds no snapshot per version to
compare an applied state with. The lines above are what stands in for it: a hand edit
under a pending plan is seen at `Up`, for what the plan touches. (Amended 2026-11-22:
drift with files pending compares with a replay, below.)

A refusal's advice to change a statement says on a file not yet applied anywhere, as
an environment that applied it would give a `ChecksumError`; elsewhere it is a
directive line, which does not change the checksum, or a new migration.

A MySQL statement that failed with nothing changed leaves nothing to clear: 1205 or
1213, or the server's refusal of a file's first DDL statement, takes the row back, as
Code `retry`, and a lock at the head of a later unit leaves a row `Up` goes on from
unasked. A model states a collation only by `schema.Collation`: without one a new table
gets `utf8mb4_bin`, and a table that exists keeps what it has, no diff and no `CONVERT`.

`resolve` mends what a history and a directory disagree on, as
[docs/migrations-operations.md](../migrations-operations.md) shows, each by a test:
`-statements`, `-adopt`, `-forget`, and `-applied` of a pending file. An applied version
below a directory's first file, when that is named `baseline`, is no missing file.
`diff -db` refuses a version above the directory's last in the database's history.

Beside this, in the same spirit, each found by running it:

- A SQLite type change is destructive by affinity. A rebuild copies through the
  new column's affinity, so `text` to `integer` turned `'007'` into `7`.
  `real` or `numeric` to `integer` kept `1.5` as a REAL, which the field's
  Go integer then failed to read on every row (amended 2026-12-20).
  NUMERIC affinity holds velox's `boolean`, `datetime(9)` and `decimal`
  columns alike, so within it only one family keeps values: `datetime` to
  `decimal`, `decimal` to `boolean` or `integer` to `boolean` is destructive
  (amended 2026-12-21).
- PostgreSQL leaves narrowing to a string or bit type of limited length to the
  assignment cast. `USING c::varchar(5)` cut the row silently. Other changes keep
  `USING`: where an assignment cast also exists, both read a value alike.
- The assignment cast to a string type trims spaces past the length, so `abc` and
  seven spaces became `abc` and two in a `varchar(5)`, unseen. A narrowing
  from a string now writes `USING CASE WHEN char_length(c) > 5 THEN c || '!' ELSE c
  END`: a value over the length, by spaces or not, fails the assignment. An array
  compares each element with its cut and appends one over the length when any
  differs. A string type that already fits, as a widening, keeps no `USING` and no
  rewrite.
- `ALTER SEQUENCE … AS` follows a serial's type. An identity's follows on its own.
- A column a foreign key references is renamed in place before a rebuild, as only
  `ALTER TABLE` rewrites the child's `REFERENCES`.
- An allow directive's target is one word, or in Go's double quotes when it has
  white space or a leading quote, so any legal identifier round-trips and a plain
  target's line, and so an applied file's checksum, does not change.
- `WithTarget(0)`, `-to 0` and `resolve -version 0` mean version 0.
- `Verify` lists the database's tables, which `Drift` by design does not.
- `foreign_key_check` covers the tables a file touches and their children, or the
  whole database when a statement cannot be read or a touched table has a trigger.
- `foreign_key_check` also covers the whole database when a table the file touched,
  and dropped, had a trigger, which may have written anywhere first.
- `foreign_key_check` is read before the file too, and only a row that was not there
  fails it. One that was is a note: SQLite's foreign keys default off, so these are
  common, and one blocked every rebuild of its table with no directive to pass it.
- A type or default as a schema spells it is the one its server prints, for `Diff` and
  drift alike: `int4` and `integer`, `now(6)` and `CURRENT_TIMESTAMP(6)`, `true` and `1`.
- `LintFile` reads files with the generated header, as a header proves nothing, and
  `WITH` bodies, `MERGE` and `UPDATE OR`. `DROP DOMAIN`, `DROP TYPE`, `DROP COLLATION`
  and `DROP PARTITION` are `drop-domain`, `drop-type`, `drop-collation` and
  `drop-partition`, `TRUNCATE PARTITION` is `delete-rows`. Render's own `DROP TYPE`
  without `CASCADE`, of a type no column uses, is not flagged.
- `Up` refuses a SQLite database in memory that ends with its connection, where it
  returned nil and left no table, as `:memory:`, `file::memory:`, `mode=memory` and an
  empty name. It writes a probe table and looks for it from a second connection of the
  pool, so a shared-cache database that another connection keeps passes.
- A PostgreSQL `_online` file without a `lock-timeout` line ran every statement with
  `lock_timeout` 0, so its `DROP CONSTRAINT`, `ADD CONSTRAINT … NOT VALID` and `SET NOT
  NULL` queued behind a long transaction, and every query of the table behind them: a
  plain `SELECT` waited 19s behind a reader in a run against PostgreSQL 18. Now only
  `CONCURRENTLY` and `VALIDATE CONSTRAINT`, which block no query while they wait for
  older transactions, run with none; the rest wait for the Config's. A lock timeout or
  deadlock at a unit's head changed nothing, and `Up` goes on from it unasked.
- A plan that changed a PostgreSQL foreign key, its `ON DELETE` or its columns' type,
  dropped it in the main file and added it in the online file, so the table had no key
  in between, and none at all while the online file waited or after it failed. A key
  or check that replaces one the plan drops is added in the main file, `NOT VALID`,
  under the locks the drop takes; only `VALIDATE` is online.
- An `Up` waiting for PostgreSQL's migration lock waited in `pg_advisory_lock`, holding
  a snapshot, which the running file's `CREATE INDEX CONCURRENTLY` waits for at its end.
  Two instances migrating at start deadlocked, and PostgreSQL cancelled the build. The
  wait is `pg_try_advisory_lock` tried again, in no transaction.
- PostgreSQL's migration lock was keyed by the history table's name alone, so two
  schemas of one database, each with its own history, waited for each other, and with
  no lock wait one was refused. The key is the schema and the name, as MySQL's lock
  names the database. A run of a velox from before takes the old key, and does not
  wait for a run of this one: upgrade every instance that migrates together.
- A run killed during a statement of a file run statement by statement left it on the
  server, which finished it after the history's count: a backfill `UPDATE` in a
  PostgreSQL no-transaction file, or any MySQL statement. The refusal's way out began
  with `apply -resume`, which ran the `UPDATE` again. On PostgreSQL a unit of one
  statement now runs in a transaction with its count (`BEGIN`, the statement, the
  count, `COMMIT`), so the server rolls back both with the session, and `-resume` is
  right. It is not done for `CONCURRENTLY`, for a statement PostgreSQL refuses in a
  transaction block or that may end one (`CALL`, `DO`), for `SET` and `LOCK`, in a file
  that begins or ends a transaction, or for a unit of more statements, whose locks it
  would hold to the unit's end (an online check's `NOT VALID` add would block the table
  through its `VALIDATE`). A statement it misses fails with 25001 before it runs, and
  runs again alone. Where the count cannot commit with the statement, a dirty version
  whose run stopped with a statement under way (no error written, a lost connection, a
  cancel) leads its way out, in `apply` and `status`, with waiting for the statement in
  the process list or `pg_stat_activity` and checking what it did, then
  `resolve -statements`, then `-resume`.
- PostgreSQL's guard read only the functions of the triggers on the table a statement
  renamed or dropped a column of. A trigger on `t` whose function wrote `audit` let a
  plan rename `audit`, `Up` returned nil, and every `INSERT` into `t` then failed with
  42P01; so did a move, a drop, and a rename or drop of a column of `audit` the body
  named. The functions of every trigger are read now, as above.
- PostgreSQL names an index in its schema, not its table. An add-index plan's `DROP
  INDEX CONCURRENTLY IF EXISTS x` dropped a hand `UNIQUE` index `x` of another table,
  the statement after it made `x` of the same shape on the plan's table, and the other
  table lost its uniqueness while `Up` returned nil. An index dropped and made again
  under one name is now refused, by the dropped one's table, when the two are on
  different tables in one file; a plan that moves a name between tables drops it in
  its main file and makes it in the online one, which is let through.
- A plan's plain `DROP INDEX x` of `t` dropped the `x` of another table, when the
  database had the name there instead. The file now carries `-- velox:drops t.x` for
  each index it drops and does not make again, and `Up` refuses the drop of an `x` on a
  table no such line names, by that table's `table.x`. A file with no line for `x`, as
  one from before the line or by hand, drops it wherever it is.
- A PostgreSQL plan that changed an index on a table that exists dropped it in one
  online unit and made it in the next. A row written in between could break a
  `UNIQUE`: run against PostgreSQL 18, a duplicate inserted after the drop made the
  build fail, and the table kept neither index and the duplicate. The new index is
  now built first as `ddl.NewIndex(x)`, `x_velox_new`, then `x` is dropped and the new
  one renamed, each a unit that runs again as it is, so one of them holds the rows
  after every unit. Codegen reserves the helper's name. The walk follows `ALTER INDEX
  … RENAME TO` of an index the file made, and compares it with the one dropped under
  the new name.
- A change of a unique constraint's index went the same way, worse: the main file
  dropped the constraint and the online file built the new index, so the table had
  no UNIQUE until the build ended, and a duplicate written then failed the build. An
  index made a constraint added the constraint in the main file while the index held
  its name, which could never run. Where a constraint is on either side, the new
  index is now built as `x_velox_new` in the online file; made a constraint with `ADD
  CONSTRAINT x_velox_new UNIQUE USING INDEX x_velox_new` when the model says one; the
  old constraint or index dropped; and the new one renamed to `x`, by `RENAME
  CONSTRAINT` or `ALTER INDEX`. Each is a unit, so a duplicate fails after every one.
- A plan that renamed an enum column and removed one of its values was refused. The
  type swap drops a partial index over the column and makes it again, and the walk
  compared the index as the database had it, over the old name, with the statement
  over the new one. The statement's keys, `INCLUDE` and predicate are now read by
  the names in the database before the file's renames.
- PostgreSQL 18's `NOT NULL NOT VALID` sets `attnotnull` and leaves the rows from
  before it unchecked. Inspect read such a column as NOT NULL, so `Drift` against a
  model that says NOT NULL found nothing while a row held NULL. It is read as
  nullable now, with a note naming the constraint, so `Drift` reports it and a plan
  to NOT NULL checks the rows.
- PostgreSQL 18's `NOT ENFORCED` foreign key or check read as `NOT VALID`, whose note
  advised `VALIDATE CONSTRAINT`, which the server refuses for it. It is a note of its
  own now, and a keep, as MySQL's `NOT ENFORCED` check is.
- A serial turned into an identity, as ent's tables are on their first plan, set the
  counter past the column's largest value and dropped the sequence. IDs that had been
  handed out to rows deleted since were handed out again: after IDs 9 and 10 were
  deleted, the next insert got 9. The sequence now gives up its name for the identity,
  which goes on from the larger of the two, and is dropped after.
- An identity turned back into a serial wrote `SET DEFAULT nextval('…')` and `DROP
  IDENTITY`. The sequence the default names is the identity's, which `DROP IDENTITY`
  drops, so the file could only roll back. Render refuses it now, with the column's
  name. An identity that becomes a plain integer is still planned.
- PostgreSQL cuts a name over 63 bytes with only a notice, so a hand-built model's
  64-byte column was made under its first 63 and the database differed from the
  snapshot from then on; MySQL refuses one over 64 characters part way through a
  file. Codegen refused such names; the migrate API did not. `Diff`, and with it
  `NewPlan`, now refuses a schema with a table, schema, column, sequence, index,
  constraint, primary key or enum type name over the dialect's limit.
- A plan refuses what can never run or would cut a value whatever it says: a `USING`
  cast to a limited type becomes the assignment cast, a truncating target under
  `alter-type` is a finding, an enum reorder over an array column and a `CONVERT TO`
  a collation of another character set are refused.

## Alternatives

- Modelling the attributes in `Column` and `Table`. The list has no end (`STRICT`,
  `ON CONFLICT`, DESC, every future clause), and an object in the schema DSL would
  be needed for each. A guard covers what is not listed yet in the same way, once
  Inspect notes it.
- `PRAGMA legacy_alter_table = ON` to let a rename run past a view. It would keep
  a view whose column the same plan renames, broken and silent.
- Detecting rebuilds by the generated header or the `-- review:` line. A hand edit
  keeps both or loses both; the statements are what runs.
- A hash of the body in the generated header, so that `LintFile` could tell a
  hand edit exactly. Files already written have none, and the edits the guard asks
  for (a directive) would void it. `LintFile` therefore skips `alter-type` in a
  file with the header, since Render writes a widening or a comment change with no
  directive to cover it; a type change added by hand there goes unseen.

## Limits

- A rebuild written rename-first (`ALTER TABLE t RENAME TO old`, `CREATE TABLE t`) is
  not recognised, nor a MySQL shape swap done with `RENAME TABLE` around a new table.
- Statements are read as written. `ON UPDATE` with another expression, or `NOT
  DEFERRABLE`, counts as kept. Any name in a rebuild's `SELECT` list counts as copied.
- A line with no value accepts whatever the database holds of it. So does a file from
  before values were written, and SQLite's lines for a foreign key's attribute, and for
  `:not-null` and `:identity`, which carry none. A hand edit that happens to be the
  value the plan expects is not seen. A value is compared as the server prints it after
  the normaliser, so a spelling it does not know is refused, the safe side.
- A file from before these lines is refused on MySQL at its first `MODIFY` that
  changes something, and on PostgreSQL and MySQL at an index it changes, until it gets
  the line: the safe side. `migrate hash` follows; the history's checksum stays.
- A constraint renamed and then added again in one file is not matched by its old
  name. `DROP CONSTRAINT IF EXISTS` and `ADD` of a key or check plan, and a `DROP` and
  `ADD` in general, count as the file's own for what the model holds; so does `COLLATE
  "default"` as a statement's collation.
- An index made again in a later file is compared only for what the model has no
  place for, as `unique`, `columns` and `where` may be another plan's work. So a hand
  `UNIQUE` is not seen when the plan drops in main and builds in the online file, which
  it does only when the name is taken or a dropped column is on the index. SQLite's
  `DROP INDEX` and `CREATE INDEX` outside a rebuild are not compared, and an expression
  key is compared as written, so a hand remake of one PostgreSQL prints otherwise is
  refused until `t.x:columns` says it.
- Views and triggers are read as words: an alias of a column's name refuses falsely,
  and a routine, an event, another database's view, or a view whose text the user may
  not read (no `SHOW VIEW`) is not seen. PostgreSQL follows a rename in views itself. Of
  its functions only a PL/pgSQL one a trigger runs is read: another that one calls, one
  a view or a default calls, and a name built into an `EXECUTE` string break unseen.
- velox sets no `statement_timeout`. One the session has can cancel an online
  file's build and leave it dirty; docs/migrations-operations.md tells operators to
  set it off for that session.
- The walk resolves a name when it reads it. A `CREATE TABLE` without a schema is taken
  as made in `Up`'s, the first of the path.
- A shared-cache database whose only other connection belongs to another pool is
  refused falsely under `SetMaxOpenConns(1)`, and one in a pool with `SetMaxIdleConns(0)`
  and nothing holding a connection passes and ends with `Up`.
- `SELECT somefunc()` that alters a table is not seen. PostgreSQL `DO` and function
  bodies are not parsed: `DO` is refused when any such attribute exists, and a false
  refusal of that kind needs the directive.
- A PostgreSQL domain target keeps its `USING` with only a finding, so it may cut a
  value if the finding is allowed.
- A pending generated SQLite file from before `velox:drops` is refused until it gets
  the directive or an allow: the safe side.
- A hand-written `velox:drops` line is an allow by another name.
- Whether a MySQL `DROP COLUMN` of a `UNIQUE` index's column would break its uniqueness
  is not read from the rows; it is refused in any case.
- A MySQL version stays dirty for a failure inside a unit, a first statement that is not
  DDL, and a statement killed. A multi-table DDL on an engine that is not atomic, as
  `DROP TABLE` of two MyISAM tables, can stop part-way though the server refused it, and
  no row is left to say so. The count is written after each unit, so a run killed with a
  statement on the server leaves a human to say which ran, by `-statements`. So does a
  PostgreSQL unit that does not commit with its count. MySQL's DML could commit with
  its count on InnoDB, but MySQL commits every DDL statement on its own, and one rule
  for every MySQL statement is kept.
- The `INPLACE` refusal is for MyISAM alone; another engine fails on the server with the
  file under way.
- A SQLite orphan is matched by table, rowid and parent. A file that renames the table,
  or rebuilds it without keeping rowids, makes its old orphans look new, and is refused:
  the safe side.
- `diff` sees a database only under `-db`, and only one, so two branches that have not
  met are found at the merge or at `apply`. `-forget` undoes nothing. `-adopt` and
  `-applied` run nothing; they check the database as the Review below says.
- `-applied` and `-adopt` read only the tables and enum types the expected schema names.
  A view, a trigger, a routine or a table in another PostgreSQL schema that a file
  makes is not compared. A hand-written last file whose change `schema.json` does not
  hold is compared as `schema.json` says.
- A new MySQL table at `utf8mb4_bin` with a string key to a table kept at another
  collation fails 3780 until `schema.Collation` states one for it.
- SQLite check text is compared by the normaliser, so a check spelled otherwise in a
  rewritten rebuild, which it cannot parse as the same, is refused.
- `LintFile` judges `MERGE` by its `WHEN` clauses, not by what they reach.
- `migrate drift` reports a hand-added column while a file is pending only by a
  replay of the files up to the applied version, on a scratch database.

## Review

An independent review found that `resolve -applied` and `-adopt` checked nothing
against the database. An operator who was wrong left a history that said version N
while the schema differed, and later files ran from a false base. Rulings, applied:

1. Both compare before they record. With M the highest version the history would then
   hold, the expected schema is `schema.json` when M is the directory's last file.
   Else it is what the files up to M make on an empty database: a temporary SQLite
   file, or `-scratch-db` (`WithScratch`) on PostgreSQL and MySQL. This keeps the
   directory without a snapshot per version: a replay stands in for one, only when
   asked.
2. The comparison is `drift`'s, unchanged: the expected schema's tables and enum types
   are read, and a table it does not name is no difference. A change refuses, as Code
   `drift`, listing each as `migrate drift` prints it, with the ways on. Warnings alone
   are notes.
3. A claim that cannot be checked refuses as Code `unverified`: a dirty version left, a
   version above the directory's last file, a file pending below M, PostgreSQL or
   MySQL with files pending above and no scratch database, or files that fail on the
   scratch database. A file may need rows a hand fix made good: `TestOperationsDocPostgres`'s
   hotfix case fails there and is forced.
4. `-force reason` records either. The history has no column for a note, and `error`
   is read only for a dirty row, so a forced clean row keeps `forced: `, the reason
   and the changes there. `status` prints it; a checked `-adopt` keeps what was there.
5. `-undone`, `-statements` and `-forget` check nothing. `-undone` and `-statements`
   leave the file to run again, against the real schema and `Up`'s checks; `-undone`
   reads only `velox.json`, so the file can be edited before it runs. `-forget`
   takes the claim away and says what the database keeps.

`TestResolveChecksTheDatabase`, `TestResolveAdoptChecks` and `TestResolveChecksByReplay`
run each case on SQLite, PostgreSQL and MySQL; `TestOperationsDoc` and
`TestResolveScratchDB` run the command line.

## Amendment, 2026-11-22: the SQL-reading heuristics are frozen

`Up`'s guard, the splitter, `LintFile` and the predicate reader read SQL by
words, not by a grammar (`guard*.go`, `split.go`, `lintfile.go`,
`predicate.go`). Their scope is frozen as of this date:

- A false refusal is expected. A file they read wrongly is refused, the safe
  side, never let through.
- `-- velox:allow unmodeled-loss [<object>]` is the way through such a
  refusal, as for any loss the file means.
- No new statement shapes are added to them. A case they miss is a Limit
  above, not a new reading. A shape they cannot split, as a trigger body, is
  marked by the file with `-- velox:statement begin` and `end`, not taught
  to the splitter.

## Amendment, 2026-11-22: a dry run checks, and drift replays

A review found that `apply -dry-run` printed the pending files and checked
nothing, so a dry run passed where the apply refused; that `migrate diff
-check` never applied the files, so a file deleted, or edited and hashed, with
`schema.json` left as it was, passed it, and `status` and `apply` too; and that
`drift` refused while a file was pending.

- `WithDryRun` makes `Up` check without changing anything. On SQLite it applies
  the files to a copy of the database (`VACUUM INTO` a temporary file, foreign
  keys as the session has them), so every check runs, each file after the ones
  before it. A transaction rolled back per file was not enough: a later file
  meets the database without the earlier ones, and `PRAGMA foreign_keys` cannot
  change inside one transaction for all. On PostgreSQL and MySQL it walks each
  file read-only, as `Up` does before it runs one, against the database as it
  is: a table an earlier pending file makes is read as absent.
- `diff -check` applies the files to an empty database and compares it with
  `schema.json`, as `Verify` does: a temporary SQLite file, or `-scratch-db` for
  PostgreSQL and MySQL, whose files SQLite cannot run, so a check without one
  is refused rather than passed.
- `drift` with files pending compares with what the files up to the last
  applied version make (`SchemaAt`), the replay `resolve -applied` uses: no
  snapshot per version is kept, and the replay stands in for one when asked.
