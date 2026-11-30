# gqlgraph

## Overview
The runtime that velox-graphql's generated Go calls, as ent's `sqlgraph` is
for ent. It runs on velox's untyped `Table` and `TableQuery`. It holds
keyset connections with lazy paging, batched edges, Relay node resolution,
where filters, and input validation and decoding. An application does not
call it, except for [node.go:LoadNode] with the generated `NodeTypes`, and
[fake.go:ConnectionFromRows] in test fakes. The generated `noder_gql.go`
wraps the node options. Compatibility follows
`veloxgql.GeneratedCodeIsVersion31`, not
semantic versioning ([doc.go:package gqlgraph]).

## Interface
- [paginate.go:Type] [paginate.go:Column] The description of a GraphQL
  type that generated code writes: name, table, key, order, always-read
  columns, fields, edges, where fields and inputs.
- [paginate.go:Paginate] `Paginate(ctx, Source, *Type, Args)
  (*Connection, error)`. [paginate.go:Args], [paginate.go:Order],
  [paginate.go:Where] and [paginate.go:WhereOf] are its inputs.
  [paginate.go:Query] wraps a query as a [paginate.go:Source].
- [paginate.go:Connection] `Page(ctx)` and `TotalCount(ctx)` run lazily.
  [paginate.go:Page] holds rows, cursors and `PageInfo`.
  [paginate.go:Page.Node] returns row `i` in an `any` and panics when `i`
  is out of range.
- [edge.go:Edge] [edge.go:Type.Edge] [edge.go:EdgeOne] [edge.go:EdgeList]
  Edges, read in batches per page.
- [node.go:ResolveNode] [node.go:ResolveNodes] [node.go:LoadNode]
  [node.go:NodeOption] Relay `node` and `nodes`, with
  [node.go:ErrNodeNotFound] and [node.go:ErrAmbiguousNodeID].
  [node.go:WithNodeType] (generic over the key type `K`) and
  [node.go:WithFixedNodeType] set the type of an ID, so a lookup is
  skipped. Generated `noder_gql.go` calls both. `LoadNode` is documented
  for an application that resolves `node(id:)` its own way, with the
  generated `NodeTypes`.
- [where.go:Filter] [where.go:NewFilter] [where.go:Not] [where.go:And]
  [where.go:Or] [where.go:Has] [where.go:HasWith] [where.go:Field]
  [where.go:ArrayField] [where.go:IDField] [where.go:EdgeIDField] Where
  filter helpers. [where.go:Filter.Pred] returns the filter's condition,
  or its error. [where.go:Cond] is the untyped condition of a nested input,
  and [wherein.go:Input] is a generated where input.
  [where.go:Ops] and [where.go:ArrayOps] hold the predicate fields of a
  scalar and of a JSON array field. [wherein.go:OpsEquality],
  [wherein.go:OpsOrder], [wherein.go:OpsText] and [wherein.go:OpsNull]
  group the predicate bits. [wherein.go:Predicate] reads a where input by
  reflection using [wherein.go:WhereField], [wherein.go:WhereKind] and
  [wherein.go:WhereOp].
- [order.go:(*Type).IsOrderField] [order.go:UnmarshalOrderField] Order
  enum helpers.
- [input.go:IDs] [input.go:MaxIDs] (1000) [input.go:Validate]
  [input.go:FromJSON] [input.go:Show] [input.go:ShowJSON] What the inputs'
  `Setters` and `String` call. `IDs` returns `[]K`, the key's own type, to
  spread into a relation handle's typed `Add` and `Remove`.
- [errors.go:InputErrorf] A BAD_USER_INPUT error. [enum.go:WriteString]
  writes a JSON string. [fake.go:ConnectionFromRows] is a DB-less
  connection for an application's test fakes.

## Invariants
- [paginate.go:pageSize] Giving first and last together, or a negative
  value, wraps `ErrBadPagination`. A size over `MaxPage` wraps
  `ErrPageTooLarge`. Without first or last the size is `MaxPage`.
  first+before, last+after and after+before are accepted.
- [paginate.go:newConnection] Order terms over `MaxOrderTerms`, or an
  unknown field or direction, are refused. The key is appended as the last
  tie-break, so the order is total. The query's Offset is cleared.
- [paginate.go:connectionBase] The query must select the key and every
  ordered own column. [ordervalue.go:exprTerms] Orderings by a relation
  aggregate or a related row's column are refused.
- [cursor.go:checkCursor] A cursor taken on another type or under another
  order wraps `ErrBadCursor`, and the message does not reveal its contents.
- [paginate.go:(*Connection).run] A page reads n+1 rows to find the next
  page. `Page` and `TotalCount` each run once.
- [edge.go:batchOf] Rows are batched only when the context's field is the
  edge's own field. The batch key includes the rendered SQL, so different
  policies never share a batch. [edge.go:edgeList] An owner with more than
  `MaxList` rows fails with `velox.ErrTooManyRows`.
  [edge.go:Edge.db] An edge reads only through the DB its row came from.
- [node.go:LoadNode] A Node type needs a one-column key. Not found and
  denied both give nil. [node.go:ResolveNodes] More IDs than `MaxPage` are
  refused before any statement.
- [nodelookup.go:lookupNodes] On a DB with Rewrite hooks no type lookup
  runs, and every type is read.
- [nodelookup.go:planFor] [nodelookup.go:cachedPlan] A plan is cached under
  the first type of its list, and a hit needs the plan's copy of the list to
  equal the list element by element, so a list built anew for each call
  hits, and one changed in place is planned again. At most `maxPlans` (32)
  plans are cached, then a new list is planned for each call.
- [where.go:checkDepth] [where.go:checkWidth] [where.go:Filter.charge]
  Filters over `MaxFilterDepth`, `MaxFilterWidth` or the node budget are
  refused with `ErrFilterTooDeep`, `ErrFilterTooWide` or
  `ErrFilterTooLarge`. [where.go:newBudget] The budget is `MaxFilterNodes`,
  times 10 under lenient filters, and never over 30000.
- [where.go:Filter.refuse] The first error wins. Lenient mode follows
  entgql: an empty nested input is `ErrEmptyWhereInput`, and false null
  checks add nothing.
- [where.go:EdgeIDField] A foreign-key ID filter does not apply the
  target's policies. `has<Edge>` and `has<Edge>With` do.
- [input.go:IDs] More than `MaxIDs` keys are refused, and duplicates are
  removed. [input.go:FromJSON] Unknown keys and mistyped values are refused
  without echoing the decoder's text.

## Side Effects
- [paginate.go:(*Connection).Page] [paginate.go:(*Connection).TotalCount]
  Run the page SELECT and the COUNT, under
  [readctx.go:readContext] (Paginate's values, the reader's deadline, no
  transaction mark).
- [edge.go:loadBatch] [node.go:loadNodes] Run batched edge and node reads
  and register their rows with `gqlcore.Add` for later edges.
- [nodelookup.go:scanTypes] Runs a raw `UNION ALL` key lookup through
  `db.Rows`. It applies no policy and reads keys only.
  [nodelookup.go:plans] A bounded global plan cache, behind a mutex.
- [wherein.go:Predicate] With a nil input it reports field names through
  `gqlcore.TellWhereNames`.
- [paginate.go:newConnection] Adds LEFT JOINs for ordering by a to-one
  edge's column.

## Verification
- Run: `cd contrib/graphql && go test ./veloxgql/gqlgraph/...`
