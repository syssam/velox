# 197. Batching without narrowing

Status: accepted, 2026-12-09. Extends 0189.

## Context

A graphql-go or gqlgen server that links velox's selection source gets two
things at once: edges batch across the rows of a page, and connections and
edges read only the columns the selection needs. An application whose own
code reads columns a client may not select, such as a field resolver, a
directive or an audit hook, gets their zero values from a narrowed read
(0189). Such an application kept the source unlinked, so every generated
edge read one row at a time. nextapp did, and measured about 20 identical
statements per page of a list.

## Decision

- `veloxgql.WithoutNarrowing()` is a DB option, held as `WithLimits`
  holds limits: every DB derived from the DB has it. On such a DB the
  connections and edges of generated code read every column, and edges
  still batch.
- `veloxgql.Narrows(db)` reports it: true unless the option was given.
- An explicit `gqlgraph.Narrow` or `NarrowIn` still narrows: the caller
  asked for it.
- The option is read in one place, `gqlgraph`'s `narrow`, which both the
  connection's and the edge's query pass through.

## Consequences

- No generated code changes; `veloxgql.GeneratedCodeIsVersion` is not
  bumped.
- Rows read are wider. A client's selection no longer bounds the bytes a
  read moves.
- A Read policy already applies to a batched edge, and a batch is keyed by
  the read each context makes (`TestBatchViewerPolicyScopes`). So an
  application can move a permission gate from a service into the target's
  Read policy, and the generated, batched edge applies it.

## Rejected

- A switch per field or per type. One per DB covers the case that asked for
  it, and a resolver that needs a column can be given one with
  `gqlgraph.Narrow` left out.
- The same nextapp report asked velox to rewrite an `OR` whose arm holds an
  edge subquery (`HasWith`, `InSelect`), which PostgreSQL cannot serve with
  a bitmap OR. No rewrite is safe for every query. Measured on PostgreSQL
  16, 1M rows, against today's correlated `EXISTS`:

  | Shape | EXISTS | UNION of key sets | `= ANY(ARRAY(…))` | `IN (…)` |
  |---|---|---|---|---|
  | Both arms selective, `LIMIT 101` | 515 ms | 0.11 ms | 0.30 ms | 594 ms |
  | Other arm unindexed, 220k child keys | 1,476 ms | 1,048 ms | over 600 s | 675 ms |
  | Other arm broad, `LIMIT 101` | 0.34 ms | 2,441 ms | not run | 0.06 ms |

  velox cannot see which shape a query has, so it keeps `EXISTS`. An
  application that knows its arms are selective resolves them as separate
  key reads and filters by key (`ID.In`). The guide's "Filtering by a
  relation" says so.
- De-duplicating identical `AND` terms. The repeated `deleted_at IS NULL`
  nextapp saw is its own condition beside the softdelete mixin's, which
  adds the term once.
