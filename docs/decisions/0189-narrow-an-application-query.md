# 189. An application's own query narrows to the selection

Status: accepted, 2026-12-01. Extends 0173 and 0171: the selection's columns,
which a connection or an edge computes for its own query, are available to a
query the application writes.

## Context

A connection and an edge read only the columns their selection needs: the key
and the foreign keys, and the column of each selected field. A query the
application writes itself, a federation subgraph's `_entities` resolver
among them, read every column, because velox cannot know what a hand-written
query's resolvers need. The backoffice example's three federation fetches
paid for it, and its documentation listed it as a known loss.

Two things stood in the way. The selection of a field that returns an
interface or a union, as `_entities` returns `_Entity`, was not read: the
rule took a field that returns the type or its connection, and nothing else.
And nothing public applied the selection's columns to a typed query.

## Decision

- `gqlcore.SelectedIn(ctx, typ)` reads the selection of a field that the
  caller says returns an interface or a union that `typ` belongs to: the
  fields its fragments on `typ`, and on the interfaces `typ` implements,
  select. The caller's say-so is required, as velox cannot see the schema;
  without it a field of another type that selects a field named as `typ`'s
  would be read as `typ`'s.
- `gqlgraph.Narrow(ctx, q, &Type)` and `gqlgraph.NarrowIn(ctx, q, &Type)`
  return a typed query reading only those columns, by the same rules a
  connection's query follows: the type's `AlwaysRead` columns, then the
  column of each selected field. A selection that holds a field that is none
  of the type's columns or edges, an application's own, cannot be narrowed,
  and the query reads every column; so does a call outside a GraphQL field.
  A column the query already left out is not added.
- `untyped.QueryColumns(q, cs...)` is `Query.Columns` by column index, which
  the typed API takes only as handles.
- velox-graphql writes `func (*E) Narrow(ctx, q velox.Query[E]) velox.Query[E]`
  and `NarrowIn` for each type that has a connection's description. They
  change the generated code: `veloxgql.GeneratedCodeIsVersion32`. The same
  release writes a one-case `switch` in a Descriptor as an `if`, which
  gocritic's `singleCaseSwitch` asks for, and so replaces
  `velox.GeneratedCodeIsVersion32` with 33.

## Consequences

- A resolver or a directive handed a row sees the zero value of each column
  the selection leaves out. One that reads a column the client did not select
  must not narrow its query. The generated method's comment says so.
- A federation fetch reads the columns its fragments select. The key must be
  in the query's selection for the representation to be matched, which
  `AlwaysRead` guarantees.
- Rejected: narrowing every query the application writes by default. velox
  cannot know what its code reads, and a column read as zero is a wrong
  answer, not an error. Also rejected: exporting only the selected field
  names, which leaves the mapping to columns, the key and the foreign keys
  to each application, and so lets one forget a column.
