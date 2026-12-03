# 196. Recursive Via: tree queries

Status: accepted, 2026-12-03.

## Context

A schema with a self-referencing edge, such as an environment's children
and parent, is a tree. Reading every row below a node, or every row above
it, is a loop: load the children, then theirs, one query a level. ent has
nothing else; a port writes the loop, or a raw `WITH RECURSIVE` that skips
the Read policy. The loop cannot be loaded with `With` for a page of
nodes, tested with `Has`, counted in an `ORDER BY` or exposed as a GraphQL
field without a resolver of its own.

edge.Via (0194) is a read-only edge derived from declared edges, read on
every path under the policies of the entities it reads. A tree walk is
one more derivation: the transitive closure of one edge.

## Decision

- `(*ViaBuilder).Recursive()` follows a Via's one edge, of the schema to
  itself, at any depth:

      edge.Via("descendants", "children").Recursive() // every row below
      edge.Via("ancestors", "parent").Recursive()     // every row above

  A recursive Via is always to-many, `Many[T]`, even over a to-one edge.
  It needs no `Where`: rule 73 does not apply. velox-gen refuses Recursive
  on a path of two edges (rule 74), on an edge to another schema (rule 75)
  and on a many-to-many edge, a join table or an edge schema (rule 76,
  checked before 72). `testdata/wrongcolumn` shows a recursive Via's
  `Where` type-checked as any Via's.
- Generated code names `velox.RecursiveVia(velox.EdgeTo[T](...),
  filtered)`, which sets the recursive flag on the relation. The Graph's
  and the load model's Via have `Recursive`; the load model is version
  11. `velox.GeneratedCodeIsVersion35`. The plugin model does not change:
  velox-graphql writes a recursive Via as it writes any to-many Via, a
  read-only connection or list field batched as an edge, so its output and
  `veloxgql.GeneratedCodeIsVersion33` do not change.
- The engine resolves a recursive Via to a `Link` whose join entity is its
  target (`Link.Recursive`, `relation.buildRecursive`). One step from a
  row r reaches the rows whose column `JoinOwner` (the edge's key on the
  rows reached: `parent_id` for children, the primary key for parent)
  equals r's column `Next` (the edge's key on r: the primary key for
  children, `parent_id` for parent); the first step starts from the
  owner's `OwnerCol`. The walk yields the rows' primary key, `JoinTarget`
  and `TargetCol`. The relation must be a Many field of an entity to
  itself whose primary key is one column, with no column named `vx_root`,
  `vx_node` or `vx_next`, the walk table's columns, which a step's
  conditions would otherwise name ambiguously; the engine refuses the rest
  when the relation resolves.
- Every read is one statement with a `WITH RECURSIVE` inside the place the
  relation is already read (`render_walk.go`):

      WITH RECURSIVE vx_t1(vx_node, vx_next) AS (
        SELECT vx1.id, vx1.id FROM environments AS vx1
        WHERE vx1.parent_id = environments.id AND <Read conditions>
        UNION
        SELECT vx2.id, vx2.id FROM environments AS vx2
        JOIN vx_t1 ON vx2.parent_id = vx_t1.vx_next
        WHERE <Read conditions>)

  - `Has` and `HasWith`: `EXISTS (<walk> SELECT 1 FROM environments AS
    vx3 WHERE vx3.id IN (SELECT vx_node FROM vx_t1) AND <conditions>)`,
    the walk correlated with the outer row.
  - The aggregates (`Count`, `Sum`…): the same, `SELECT COUNT(*)` in a
    scalar subquery; bound to a row's key when `After` pages by one.
  - `With`, `LoadEach`, `LimitEach` and `CountEach`: the per-owner read
    joins the walk from every owner's key at once, which carries the key
    each row was reached from: `JOIN (WITH RECURSIVE vx_t1(vx_root,
    vx_node, vx_next) AS (… WHERE vx1.parent_id IN (<keys>) …) SELECT
    vx_root, vx_node FROM vx_t1) AS vx_j ON vx_j.vx_node =
    environments.id`, partitioned by `vx_j.vx_root` as a many-to-many
    relation's join entity is. `With` without `LimitEach` reads so too,
    capped by the owner query's `MaxRows` as a plain `With` is.
  - `QueryX` and `Of`: `environments.id IN (<walk from the owners' keys>
    SELECT vx_node FROM vx_t1)`.
  - `Join` is refused, as for any to-many relation; edge setters are
    refused, as for any Via.

  Each step's conditions are written unqualified, as an EXISTS's are, and
  bind to the step's table. PostgreSQL 18, MySQL 8.4 and SQLite each
  correlate a recursive CTE inside `EXISTS`, inside a scalar subquery and
  inside a derived table, so no dialect needs an uncorrelated form
  (`internal/integration/tree_test.go` runs every path on the three).
- `UNION`, not `UNION ALL`: a row reached twice is kept once, so a cycle in
  the data ends the walk. A row in a cycle is its own descendant: in the
  tests, 8 and 9 are each other's parent, and each has both below it; 10
  is its own parent and has itself below it.
- The policy applies per step, fail closed. The target's Read policy,
  interceptors (soft delete) and `WithFilter` filters, its `JoinOn` from
  the scope, are in the first step and in the recursive step. A row the
  reader cannot see hides its whole subtree, for `descendants`, and every
  row above it, for `ancestors`, exactly as a loop that loads one level at
  a time under the policy would. The rows reached also meet the target's
  conditions as any relation's rows do. A policy's error fails every path.
- The Via's `Where` narrows only the rows the walk reaches, not the walk:
  `live_descendants` (`Where(FieldEQ("live", true))`) finds a live
  grandchild under a child that is not live. The tests show both.
- The parent column's index: each step reads rows by `JoinOwner`. For
  `descendants` that is `parent_id`, which without an index is a scan of
  the table per step; measured, PostgreSQL also needs fresh statistics
  before it uses the index on a tree loaded in bulk. velox-gen warns when
  no index starts with the column (`codegen.RecursiveViaWarnings`, as
  `SoftDeleteWarnings` warns), and adds none: velox-gen adds no index for a
  foreign key either (0114, as ent), so adding one here would make the
  Recursive call change the migration. `ancestors` reads by the primary
  key and is never warned of.
- MySQL ends a walk deeper than `cte_max_recursion_depth`, 1000 by
  default, with an error; the guide says so. PostgreSQL and SQLite have no
  such limit.

## Compile cost

`velox.RecursiveVia` is a function, like `Via`; `Rel` did not change
(7298 bytes). `Link`'s `Recursive` and `Next` and `EachClause`'s
`Recursive` and `Next`, measured with `TestGenericTypesCompileSmall`'s
method, took `entityDescriptor` from 149914 to 150132 bytes (+218),
`entityDescUse` from 818500 to 818718, `entityDescHooks` from 864126 to
864344 and `entityDescMixin` from 909586 to 909818. No bound moved.

## Benchmark

`go test -run '^$' -bench '^BenchmarkTree$' -count 6 ./internal/integration`
reads every environment below the root, with an index on `parent_id` and
fresh statistics: before, a loop of `LoadEach` of children, one statement
a level, the read a program wrote without this edge; after, `With` of
`descendants`, one statement. Apple M3 Max, PostgreSQL 18 and MySQL 8.4 in
Docker, benchstat of the two (levels is the base). The trees are a
bushy one (fanout 10, depth 3: 1110 rows), a binary one (fanout 2, depth
10: 2046 rows) and a chain (depth 50):

| database, tree | levels | recursive | |
| --- | --- | --- | --- |
| SQLite, fanout 10 depth 3 | 3.267 ms ± 20% | 4.073 ms ± 9% | +24.67% (p=0.002) |
| SQLite, fanout 2 depth 10 | 14.71 ms ± 131% | 10.25 ms ± 56% | -30.27% (p=0.026) |
| SQLite, chain of 50 | 1079.8 µs ± 14% | 451.8 µs ± 29% | -58.16% (p=0.002) |
| PostgreSQL (pgx), fanout 10 depth 3 | 7.030 ms ± 49% | 3.022 ms ± 72% | -57.01% (p=0.015) |
| PostgreSQL (pgx), fanout 2 depth 10 | 22.40 ms ± 79% | 21.63 ms ± 37% | ~ (p=0.818) |
| PostgreSQL (pgx), chain of 50 | 64.826 ms ± 18% | 5.196 ms ± 78% | -91.99% (p=0.002) |
| PostgreSQL (database/sql), fanout 10 depth 3 | 10.763 ms ± 8% | 8.510 ms ± 8% | -20.93% (p=0.002) |
| PostgreSQL (database/sql), fanout 2 depth 10 | 16.34 ms ± 45% | 14.42 ms ± 17% | ~ (p=0.937) |
| PostgreSQL (database/sql), chain of 50 | 23.978 ms ± 67% | 1.156 ms ± 22% | -95.18% (p=0.002) |
| MySQL, fanout 10 depth 3 | 6.209 ms ± 17% | 6.206 ms ± 19% | ~ (p=0.818) |
| MySQL, fanout 2 depth 10 | 15.794 ms ± 108% | 8.543 ms ± 20% | -45.91% (p=0.002) |
| MySQL, chain of 50 | 24.829 ms ± 10% | 1.583 ms ± 34% | -93.62% (p=0.002) |
| geomean | 11.52 ms | 4.538 ms | -60.59% |

The machine was not idle: the spread is wide, and the figures for the
binary tree say little. Memory is steadier. The recursive read allocates
19% to 47% more bytes on the bushy tree, for the owner key read with each
row, and 4% to 16% fewer on the binary one; on the chain, 72% to 77%
fewer bytes and 80% to 85% fewer allocations, as it sends one statement
for fifty. A one-statement walk wins as the tree deepens, and loses on
SQLite, an in-process database with no round trip to save, when the tree
is wide and shallow. velox does not choose between the two at run time:
the loop stays a few lines with `LoadEach` of the declared edge.

## Rejected

- **A materialized path, a closure table or ltree**: each is a schema
  shape or a database type, which the application maintains on every
  write; velox reads the edges the schema already has.
- **A depth column or `MaxDepth` in this version**: a depth makes each row
  of the walk distinct by its depth, so `UNION` no longer ends a cycle and
  the walk would rely on the bound alone; a depth to return also needs a
  place in the row, which an entity has none for. It can come later as a
  bound on the walk with the cycle check kept.
- **The policy on the result only**: the walk would go through rows the
  reader cannot see and return the rows below them, which leaks the shape
  of the tree under a hidden node and disagrees with a loop that loads
  level by level under the policy.
- **Recursion over a path of two edges**: a step through a middle entity
  would apply two entities' policies per step and nest a join in the
  recursive term; a tree is one edge.
- **`UNION ALL`**: it keeps every path to a row, and a cycle never ends.
- **An uncorrelated form for every path**: a walk from every row of the
  table to filter afterwards reads the whole closure; each dialect
  correlates, so only `With` and `Of`, which know their owners' keys,
  start from keys.
