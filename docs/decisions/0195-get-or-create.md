# 195. GetOrCreate

Status: accepted, 2026-12-03.

## Context

"Find the row by its unique key, or insert it" is a common write: a user
by email, a tag by name, a counter by day. Django has `get_or_create`,
Laravel `firstOrCreate`, GORM `FirstOrCreate`. ent has none: a port writes
a query and then a create, which races, or a create with
`OnConflict(...).DoNothing()` and then a query.

Written by hand, the race is easy to get wrong. A read then an insert lets
two callers both miss and both insert, and the loser gets a unique
violation. An insert then a read runs the insert hooks and the Insert
policy on every call, sends an INSERT that changes nothing, and burns a
sequence value each time on PostgreSQL: a kept `ON CONFLICT DO NOTHING`
takes one (a run: ids 1, kept, then 3).

## Decision

`InsertQuery.GetOrCreate(ctx) (bool, error)`:

    created, err := db.Insert(&u).OnConflict(veloxgen.Users.Email).GetOrCreate(ctx)

1. Read the row whose `OnConflict` columns hold `u`'s values, and
   `OnConflictWhere`'s conditions, as a query does: under the Read policy,
   the interceptors and the `WithFilter` filters. The values are `u`'s with
   its defaults filled and `Set`'s column setters stored, as `Exec` would
   insert them. A row found is copied into `u`, Source included, and
   GetOrCreate returns `false`. No insert hook runs.
2. Otherwise insert `u` as `Exec` does: defaults, setters, hooks,
   validators, the Insert policy and change recording. The conflict keeps
   the existing row. On PostgreSQL and SQLite that is `ON CONFLICT (cols)
   DO NOTHING`: a kept row returns no row through RETURNING, or counts 0
   without it. On MySQL `DoNothing` cannot tell: under `clientFoundRows` a
   kept row counts 1, as an inserted one does. There the insert is a plain
   INSERT, and a unique violation is the conflict. A row inserted returns
   `true`.
3. After a conflict, read again, by `u`'s values as the hooks left them.
   A row found is copied into `u`, and GetOrCreate returns `false`; the
   insert hooks have then run, with `Affected` 0. No row is the hidden-row
   ruling below. There is no loop: one insert at most.

- A unique violation on another key is returned as it is. PostgreSQL and
  SQLite raise it, as `DO NOTHING` with a target swallows only the target's
  conflicts (`TestGetOrCreateOtherKey`: a primary key that collides while
  `(org_id, number)` is new). MySQL reports a duplicate on any key, so after
  a duplicate and an empty second read velox reads the key's row without
  the policies, the interceptors or the filters (`WithoutPolicy` and an
  unscoped statement, as `readUpserted` reads an upsert's key). A row there
  is the hidden-row case; none means another key, and the violation is
  returned.
- Refusals, before any statement: no `OnConflict`; columns that are not the
  primary key or a unique index of the entity, in any order (the
  descriptor's `Indexes`, which velox-gen writes for each unique index and
  `Unique` field); `Update`, `UpdateAll`, `UpdateSet`, `UpdateWhere`,
  `DoNothing` or `OnConstraint`; `InsertAll` and `InsertBulk`; an edge
  setter, as a row found would silently not get its edges (an owner-side
  key is a field to set on the entity); a NULL in a conflict column, which
  matches no row of a unique key; `OnConflictWhere` on MySQL, as in `Exec`.
- A hook that does not call next fails GetOrCreate: there is no row to give.
- `untyped.TableInsert.GetOrCreate` is the same: the work is the engine's
  `GetOrCreate`, given the insert's `send`, so the untyped method is a few
  lines.

### The lookup values and a scope

The first read runs before any hook, so a value a hook fills is not in it.
A scope's mixin fills `org_id` in a hook (`scope.Key`'s `From` and
`m.Fill`). Leaving `org_id` zero, the first read asks for `org_id = 0`, which
the Read policy's `org_id = <caller's>` contradicts: it misses. The insert
then gets the caller's org from the hook, conflicts, and the second read,
by the filled value, finds the caller's row. So the INSERT's values and the
second read's agree, and the Read policy confines both reads to the caller's
scope: GetOrCreate never returns another scope's row. A row named with
another scope's `org_id` misses the first read and is refused by the
Insert policy with `scope.ErrMismatch` (`TestGetOrCreateScoped`). The cost
of leaving the column to the hook is the insert attempt on every call that
finds the row; the guide says to set it on the entity.

velox does not run the hooks for the first read: a Before hook may do
anything, and running it without the insert would be a write's side effect
on a read.

### The race, per dialect

- **PostgreSQL**, outside a transaction: each statement is its own. Two
  callers miss; one inserts, the other's `DO NOTHING` waits for the first's
  commit, keeps the row and returns none; its second read sees it. Inside
  a READ COMMITTED transaction the same holds: `DO NOTHING` raises nothing
  and ends nothing, and the second read takes a new snapshot. Under
  REPEATABLE READ or SERIALIZABLE, PostgreSQL fails a `DO NOTHING` whose
  conflicting row the snapshot does not hold with a serialization failure
  (a run: "could not serialize access due to concurrent update"), which is
  returned, and which a transaction's retry option retries.
- **MySQL**, outside a transaction: the loser's INSERT gets 1062, which
  ends no transaction, and its second read sees the committed row. Inside a
  transaction, InnoDB's REPEATABLE READ reads the snapshot of the first
  read, which predates the winner's row: a plain second read found nothing
  and GetOrCreate returned the violation (shown by
  `TestGetOrCreateAfterConcurrentInsert` and `TestGetOrCreateRace` with
  the lock removed). So inside a transaction the second read, and the
  existence read, are `FOR SHARE`, which reads the latest committed version.
  A failed INSERT rolls back only itself.
- **SQLite** serializes writers, so the race is between statements: the
  loser's `DO NOTHING` keeps the row, and its second read sees it.

`TestGetOrCreateRace` runs eight goroutines on one key on each dialect,
outside a transaction and, on PostgreSQL and MySQL, each in its own: one
inserts, and all get the same ID. `TestGetOrCreateAfterConcurrentInsert`
inserts the row from another connection between the read and the insert,
inside and outside a transaction, and from the transaction's own hook, and
checks that the transaction goes on and commits.

No savepoint is needed. On PostgreSQL and SQLite the conflict raises
nothing. MySQL's duplicate key rolls back the statement, not the
transaction. A recording DB (`Record`) runs the insert in a transaction or
savepoint of its own already. Outside a transaction no transaction is
opened: each step is one atomic statement, and step 3 handles the race.

### The hidden row

When the second read finds nothing, the row exists (the database said so)
and the caller cannot see it: a Read policy, an interceptor, such as soft
delete's, or a filter hides it. GetOrCreate fails with a `*PolicyError` of
`OpInsert` whose cause reads "the existing row is hidden from this
GetOrCreate", as an upsert fails when its conditions hide the conflicting
row ([0111](0111-upsert-setters-hook-conditions-tx-hooks.md)). It is not
`ErrNotFound`: the row is there, and an insert of it cannot succeed.

Since 2026-12-21 a read past the policies tells that row from one this
transaction cannot see at all: deleted after the insert met it, or, under
PostgreSQL's REPEATABLE READ or SERIALIZABLE, committed after the
snapshot. That fails with an error matching `ErrNotFound` that says to run
it again; it was a `*PolicyError` too, a denial with no policy behind it.
And a key column that holds NULL until a hook fills it skips the first
read rather than failing it.

This reveals that a row with that key exists, as an upsert's error does,
and as the unique violation of a plain insert does. velox does not hide it:
no write can, since the database refuses the second row.

A soft-deleted row under a unique key over every row is such a row. The
velox-gen warning for unique keys of soft-delete entities
(`SoftDeleteWarnings`) and the guide's soft-delete section point at the
partial key; `OnConflictWhere(T.DeletedAt.IsNull())` names it, and then
GetOrCreate inserts a live row (`TestGetOrCreateSoftDeleted`).

## Consequences

- New: `InsertQuery.GetOrCreate`, `untyped.TableInsert.GetOrCreate`. No
  generated-code change; `GeneratedCodeIsVersionN` stays.
- Compile cost (`TestGenericTypesCompileSmall`, before and after): one
  variable of `InsertQuery` stays at 9316 bytes; entityDescUse goes from
  815454 to 817386 bytes, entityDescHooks from 861102 to 863028 and
  entityDescMixin from 906536 to 908436, about 1.9 KB each, within the
  recorded bounds. An empty body measured 320 bytes, the declaration; the
  rest is the generic body, which calls `check` and hands the engine
  `send`. Copying the query to bind `send` (`ins := q`) cost 38 bytes more,
  so the method binds its own copy.
- The engine copies the found row into the entity with reflect, through
  the entity's `Kit`: no generic copy is compiled.
- On PostgreSQL and SQLite, a Rewrite hook that drops the insert's
  RETURNING leaves no row back for an insert that wrote one: GetOrCreate
  reads the row again, finds it, and reports `created` false. The entity
  holds the right row. Counting the rows another way for such an insert
  would change every insert's read-back for one hook's shape.

## Rejected

- Insert first, always (`DO NOTHING`, then read on a kept row): every call
  runs the insert hooks and the Insert policy, sends a write, burns a
  sequence value on PostgreSQL, and on a recording DB opens a transaction.
- Read, then insert, without the second read: two callers that miss both
  insert, and one gets the unique violation. A loop on it is unbounded
  under a hidden row.
- A Query-side `FirstOrCreate(attrs, values)`: two value sets, one for the
  match and one for the insert, with no check that the match is a unique
  key, so its read may match several rows and its insert may add a second
  match.
- GORM's `FirstOrCreate`: it matches by the struct's non-zero fields, so a
  zero is no condition, and it reads, then inserts, with no conflict
  handling: the race above. velox matches by a declared unique key and
  keeps the concurrent row.
- A `FOR SHARE` second read on every dialect: on PostgreSQL READ COMMITTED
  a plain read already sees the committed row, and SQLite has no locking
  read.
