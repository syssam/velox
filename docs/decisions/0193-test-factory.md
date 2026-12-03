# 193. veloxtest.Create, a test factory

Status: accepted, 2026-12-03.

## Context

A test that needs a row writes every NOT NULL field by hand, and the row of
every required relation before it. Laravel's factories, factory_bot and
Bob's generated factories fill those for the test: a value for each field,
and a parent row for each required relation, with the test naming only what
it checks. velox had none: `veloxtest` opens a database and counts
statements, but makes no rows.

velox-gen's metadata already holds what a factory needs, at run time and
for every entity: each column's type, nullability, defaults, validators
(`Descriptor.Check`) and required relation (`RequiredEdge`), and each
relation's target through the package's entity table (ADR 0081), as a
condition by name finds it.

## Decision

- `veloxtest.Create[E](t, ctx, db, setters...) *E` inserts a new E with
  `db.Insert(...).Set(setters...)` under a context `engine.FactoryContext`
  marks, and fails t with the error. It takes velox's own setters, so a
  test overrides a column as it sets one in the application; a setter's
  value is kept, zero or not, as ADR 0136 says.
- The insert is `db.Insert`'s: defaults, hooks, validators and policies run.
  The factory works in two steps around the hooks:
  - Before them, each NOT NULL column without a default that nothing set gets
    a generated value, marked provisional in `MutationState.Factory`. A
    hook's `Fill` replaces a provisional value as it fills a zero column, and
    then keeps it, so a scope's or a stamp's mixin fills its column as it
    does in the application, and a hook that checks a value sees one.
  - After them, each key of a required to-one relation still unset gets a
    new row of the relation's target, inserted first under the same context,
    so it is made the same way. A hook can name the row before. A chain of
    required relations that comes back to an entity being made is an error
    naming the column to set.
- Values: text and integers take a number unique in the process (a unique
  index holds); an enum, a type with velox-gen's `Values()`, its first value
  that passes; a time now; bytes some text; a 16-byte array random bytes; a
  float or a bool a small value. Each candidate is checked against the
  column's validators and the first that passes is taken; when none does,
  Create fails naming the field. A column of another type is left as it is,
  unless its zero value fails a validator. Nullable columns, columns with a
  default, the database's integer key, the Version column, JSON columns and
  optional relations stay unset.
- The rows are made outside a transaction: Create's entity keeps the DB the
  test passed as its source (ADR 0171), which a transaction's DB would not
  be after its commit. The doc says to wrap the test in `RolledBack` or give
  it its own database.
- Nothing is generated per entity. `GeneratedCodeIsVersion33` stays. Outside
  a factory an insert pays one `ctx.Value` and each `Fill` a nil check. The
  factory's state is an unexported `*[]int` in `MutationState`, which keeps
  it at 240 bytes, its allocation size class before, and adds 54 bytes to an
  entity package's export data (`TestGenericTypesCompileSmall`: 149406 to
  149460). Two shapes cost more and were dropped: a `[]int` field made
  `MutationState` 256 bytes, 16 more on every write that runs hooks, and a
  named `*FactoryState` with methods added 494 bytes to every entity
  package. The check sits inside `Insert`'s escaping closure, not before
  it, as a variable it captured cost 16 bytes an insert.
- `BenchmarkInsert` (internal/apitest), on SQLite, before and after, 10 runs
  each, benchstat: allocs/op 52 and 87, B/op 3383 and 4543, unchanged on
  the plain and the hooked insert; sec/op within noise, whose sign followed
  the order of the runs.

## Rejected

- Fill after the hooks only. A scope's `Fill` would win, but a hook that
  checks a column, the test model's `needsTitle`, would see it empty.
- Fill before the hooks only, as plain values. A scope's `Fill` would find
  its column set and keep the generated value, which the scope's Insert
  policy then refuses as another organization's.
- A definition per entity, as Laravel's `definition()` and Bob's generated
  factory. A Go function that returns setters is one already:
  `veloxtest.Create(t, ctx, db, published()...)`. A registry adds a
  concept and generated code for what plain Go does.
- `CreateN`, `Build`, states and sequences. A loop creates n rows, a struct
  literal builds one without a database, and a function of i varies them.
- Random fake data (a faker). The root module depends on its three drivers
  only, and a test that fails on one run should fail on the next: the values
  are deterministic within a run.
- YAML fixtures, as Bun's `dbfixture`. They are not type-checked.
- Assertions, as Laravel's `assert_database_has`. The Google Go style guide,
  which velox follows, advises against assertion helpers; a typed query and
  `if` say the same.
