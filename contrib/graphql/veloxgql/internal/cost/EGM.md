# cost

## Overview
The cost model behind `gqlgenx.Cost` and `gqlgenx.CostLimit`. It counts
what an operation reads and sends from its parsed document, before any
statement runs. The data part (rows and statements) is held by `MaxCost`.
The introspection part is held by `MaxIntrospectionCost`. It is a pure
computation.

## Interface
- [cost.go:Limits] `MaxPage`, `MaxList` and `MaxIntrospectionCost`.
- [cost.go:Total] `Total(schema, op, vars, l) int`: data plus meta.
- [cost.go:Of] `Of(...) (data, meta int64, list string)`, where `data` is
  rows plus statements plus per-row statements and `list` is the first list
  of objects charged (`Type.field`).
- [cost.go:InputWeight] The weight of an input object: 1 plus one per 16
  fields.

## Invariants
- [cost.go:add] [cost.go:mul] Costs saturate at 1<<62.
  [cost.go:Total] clamps to `math.MaxInt`.
- [cost.go:cost] A selection's cost has four parts. `rows` and `perRow`
  are for one value of the parent type, and a multiplier applies to them.
  `statements` run once for all the parent's values, as a batch reads a
  generated edge for every row of its level. `meta` is introspection's.
  [cost.go:Of] counts the root as one value, so its `perRow` runs once.
- [cost.go:runsStatement] Each statement-running field costs
  `statementCost` (100): a root field, a connection, its `totalCount`, or a
  field of an object type. A connection edge's `node` costs no statement,
  and nor does a field of a scalar or an enum.
- [cost.go:perParent] [cost.go:batched] A statement-running field of an
  object type below the root, and not of a connection type, without
  `@goField(batched: true)` is the application's resolver. Its 100, its
  input objects and every statement below it go to `perRow`: they are
  charged once for each value of its parent, with the parent's multipliers
  applied, and once for each value it returns. A field with
  `@goField(batched: true)`, which velox-graphql gives each generated edge
  under gqlgen, keeps its statements in `statements`.
- [cost.go:inputs] [cost.go:size] [cost.go:sizeOf] The size of a field's
  input-object arguments is added to its statements. Each value counts 1,
  and a string counts 1 more per `stringUnit` (128) bytes. An input object
  adds [cost.go:InputWeight]. A variable is sized from its value, else from
  its default.
- [cost.go:scans] Scan predicates (Contains, HasPrefix, ..., has<Edge>With)
  and [cost.go:countScan] count orders add `scanCost` (2000).
- [cost.go:pageOf] A connection's page is `first`, else `last`, else
  `MaxPage`. [cost.go:listRows] A plain list multiplies by `MaxList`, or by
  a smaller `@goField(maxList:)`.
- [cost.go:nodeTypes] [cost.go:idCount] `node` and `nodes` cost one
  statement per Node type, and as many rows as IDs.
- [cost.go:spread] [cost.go:skipped] A named fragment is costed once per
  page size, and cycles terminate. `@skip` and `@include` are honoured.
- [cost.go:writes] [cost.go:deletes] Mutations add write costs per input
  object, and delete fields add a cost per join.
- [cost_meta.go:metaWalk.step] Introspection is counted in steps, memoized,
  and stops at `MaxIntrospectionCost`.

## Side Effects
- None. All state lives in a per-call `coster` ([cost.go:costOf]).

## Verification
- Run: `cd contrib/graphql && go test ./veloxgql/internal/cost/...`
