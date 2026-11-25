# 191. Columns and Omit read the primary key

Status: accepted, 2026-11-25.

## Context

`Query.Columns(cs...)` read only the columns it was given, and the other
fields kept their zero values, the key included. ent's `Select` reads the
ID as well as the fields it names. Since
[0171](0171-entities-carry-their-source.md) an entity carries the DB that
read it, and its edge reads (`x.QueryLines()`), `db.Save(&x)` and
`UpdateOne` find its row by its key. An entity read with `Columns(U.Name)`
had the key 0, so `QueryLines` read the lines of row 0 and returned none,
with no error (`TestColumnsReadTheKey` showed 0 lines where there are 2).
nextapp's compatibility layer added the ID by hand to keep veloxe's
behaviour.

## Decision

- `Query.Columns`, `Query.Omit` and `untyped`'s `TableQuery.Columns`
  always read the entity's primary key, every column of it, whether named
  or omitted (`engine.WithKey`). `Reads` of a key column is then true.
- velox's own reads that scan exactly the columns they name (the read-back
  of defaults after an insert, a recorded write's old values, an edge
  set's owners) use the engine's unexported `columns`, which adds nothing.
- A read of values without the key is `Select`'s (`Rows`, `velox.Scan`),
  which returns no entities.
- `Omit` of every column reads the key alone; it was refused as selecting
  no columns. velox-graphql's `Paginate` no longer checks that the query
  selects the key: it always does.

## Consequences

- Each `Columns` read sends one more column, unless the key was named.
- The generic `Columns` and `Omit` grow each entity package by about 570
  bytes (`TestGenericTypesCompileSmall`).
- No generated-code change; `GeneratedCodeIsVersionN` stays.

## Rejected

- Keeping the old rule and documenting it: an entity without its key
  turns every key-based call into a silent no-op.
- A key added in the engine when the statement runs: the load checks
  (`CheckLoads`) read `st.Columns` before that, and the engine's own exact
  reads would need a flag on every statement.
