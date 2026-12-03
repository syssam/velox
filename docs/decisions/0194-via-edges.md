# 194. edge.Via: read-only edges derived from declared edges

Status: accepted, 2026-12-03.

## Context

A schema often wants an edge it does not store: a project's deployments,
which are its environments' deployments, or its live environments, which
are its environments with `live` set. ent has no edge for either. A port
reads them with `QueryEnvironments().QueryDeployments()`, one owner at a
time, so a page of projects cannot load them with `With`, filter by them
with `Has`, or count them in an `ORDER BY`. GraphQL then has no field for
them unless the application writes a resolver and its batching. Laravel
calls the first shape `hasManyThrough`, and the second a relation with a
`where`.

velox already has `edge.Through` (0109's edge schemas): the edge schema of a
many-to-many edge. That name is taken.

## Decision

- `edge.Via(name, path...)` declares a Via, a read-only edge derived from
  declared edges. It has `Where`, `Comment` and `Annotations`, and nothing
  that stores an edge (`Unique`, `Required`, `Field`, `StorageKey`,
  `OnDelete`). Its path is one edge of the schema, which then needs `Where`,
  or two: an edge of the schema and an edge of that edge's target. The
  builder records an error for no path, a path of more than two edges and
  an empty name; velox-gen refuses the rest:
  - rule 71: a path edge that does not exist, with the nearest name;
  - rule 72: a path edge that is many-to-many, a join table or an edge
    schema;
  - rule 73: one edge without `Where`, which would be the edge again;
  - rules 3, 4, 30 and 56: a name or Go name taken by a field or an edge.
- A Via is to one when every edge of its path is.
- `Where` takes `velox.Predicate` values by name, as a Policy returns
  (0040). velox-gen type-checks them against the Via's target, as it checks
  a Policy's, and refuses a Via named inside a Via's `Where`, which would
  resolve one relation while resolving another. `testdata/wrongcolumn`
  shows the refusals. At run time velox reads the conditions from the
  Descriptor's `Schema` value, as it reads behaviour: `bind` walks the
  schema's and its mixins' `Edges()` and gives each Via's conditions to
  `engine.SetViaWhere`. Generated code holds no condition. A Via that
  velox-gen marked filtered and whose conditions are not found fails its
  first use. velox-gen names the schema's value in the Descriptor when a
  Via has `Where`, and sets `EntityTable`, which the target needs to
  resolve an edge by name.
- velox-gen writes a Via after the entity's edges, as
  `velox.Via(velox.EdgeTo[T](...), filtered)` for one edge and
  `velox.Via(velox.EdgeThrough[Mid, T](...), filtered)` for two: the middle
  entity is the join entity of an `EdgeThrough`, keyed by the two edges'
  columns. Its handle is a `velox.Rel[E, T]`, its field in `XEdges` a
  `velox.One` or `velox.Many`, and it has a `QueryX`. The Graph keeps Vias
  in `Entity.Vias`, apart from `Edges`, so migrate, the DDL and every
  storage rule see none: a Via has no table, column or index.
- Every read applies the Read policy and interceptors of the middle entity
  and of the target, and the Via's `Where`, fail closed. A many-to-many
  edge refuses a join entity with a Read policy; a Via does not, as its
  middle entity is an entity of its own:
  - `Has`, `HasWith` and the aggregates write the middle entity's
    conditions in the EXISTS or correlated subquery that reads it
    (`Link.JoinOn`), and the target's and the Via's after it;
  - `LimitEach`, `LoadEach` and `CountEach` read the middle entity in a
    `SELECT DISTINCT` under its conditions (`EachClause.JoinOn`);
  - `With` without `LimitEach` reads the middle entity in a statement of
    its own, which its scope filters;
  - `Of`, and so `QueryX`, reads the targets whose middle row is the
    owner's and visible.
  `internal/integration/via_test.go` shows a row excluded on each path, on
  SQLite, PostgreSQL and MySQL, for a middle row the reader may not see
  whose target it may see, and for a Via whose middle entity is its target.
- `Join` reads a Via of one to-one edge, with its `Where` in the ON clause.
  It refuses a Via of two edges, which would need a second join.
- A write through a Via is refused by the engine: `Set`, `Add`, `Remove`
  and `Clear` fail with "it is a Via edge, derived from declared edges and
  read-only".
- velox-graphql writes a Via as a read-only field: a connection or a list
  when it is to many, a nullable object when it is to one, batched as an
  edge. It is in no create or update input. It has no `has<Edge>` filter
  and no order: a filter would be trivial to write, but it would duplicate
  `hasX` of the edges the Via is derived from with different visibility
  rules, which a client cannot see. `WhereEdge`, `OrderField` and
  `OrderVia` on a Via, and `WhereInputEdges` naming one, are refused. The
  plugin model has `Entity.Vias`; velox-graphql appends them to the
  entity's edges in their relation order (`sdl.WithVias`). Its output for a
  schema without Vias does not change, so `veloxgql.GeneratedCodeIsVersion33`
  stays.
- `velox.GeneratedCodeIsVersion34`: generated code names `velox.Via`. The
  load model is version 10.

## Compile cost

The handle is a `Rel` with a run-time refusal of writes, not a new type.
Measured with `TestGenericTypesCompileSmall`'s method, the bytes a package
takes beyond one that imports velox:

| package | bytes |
| --- | --- |
| one variable of `velox.Rel[E, E]` | 7298 |
| one variable of a prototype `velox.ViaRel[E, E]`, wrapping `Rel` with its read methods | 25270 |
| two handles, both `Rel[E, F]`, one loaded with `With` and tested with `Has` | 200638 |
| the same with the second handle a `ViaRel[E, F]` (`With(v.Rel())`) | 225468 |

A `ViaRel` costs about 25 KB more in each package that holds one, and every
API that takes a `Rel` (`With`, `LoadEach`, `CountEach`, gqlgraph's
batches) would need a second form or a conversion. A Via's write fails
when the statement runs instead of when it compiles; the handle's doc says
it is a Via and that no edge setter writes it.

The engine's new fields (`EdgeDescriptor`'s via, `Link`'s `Via`, `Where`
and `JoinOn`, `EachClause`'s `Via` and `JoinOn`) took `entityDescriptor`
from 149406 to 149862 bytes, `entityDescUse` from 815454 to 816036,
`entityDescHooks` from 861102 to 861680 and `entityDescMixin` from 906536 to
907164. `Rel` did not change. The insert path did not change, so
`BenchmarkInsert` was not rerun.

## Rejected

- **Latest or oldest of many** (a has-one-of-many, Laravel's
  `latestOfMany`): it is `With(rel.OrderBy(...).LimitEach(1))` already, and
  as an edge it would need an order in the schema and a per-owner window in
  `Has` and `Join`.
- **Many-to-many hops**: a join table and an edge schema each add a table
  to the path, and an edge schema has its own behaviour. Two hops through
  two foreign keys keep every read one EXISTS or one join deep; a
  many-to-many edge is already an edge, read with `HasWith` of its target.
- **Paths of more than two edges**: each edge adds a nesting level to every
  statement and a middle entity whose policy applies. Two cover
  has-many-through; a longer path is a Via of a Via, which is refused, or a
  query.
- **Reusing the name `Through`**: `edge.Through` is the edge schema of a
  many-to-many edge (0109), in ent and in velox. An edge's `Through(...)`
  meaning two things would make a port's schema read wrongly.
- **`Where` in generated code**: velox-gen would have to copy closures and
  values from the schema, which 0040 rejected for behaviour.
