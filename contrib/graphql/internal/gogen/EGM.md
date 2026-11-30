# gogen

## Overview
Writes the Go code that velox-graphql generates. It writes one
`<label>_gql.go` per entity with a GraphQL type: its connection, edge
methods, `PaginateQuery` and its options, order and where inputs, and
mutation inputs with `Setters`. Under `node=on` it also writes
`noder_gql.go`. Under `only=enums` it writes enum marshalers only. Every
name comes from the [`sdl`](../sdl/EGM.md) Surface. The generated code
calls [`veloxgql`](../../veloxgql/EGM.md) and
[`gqlgraph`](../../veloxgql/gqlgraph/EGM.md). It also imports the root
`velox` and `velox/untyped` packages ([render.go:veloxPath],
[render.go:untypedPath]).

## Interface
- [render.go:Render] `Render(m, outPath, outPkg) ([]plugin.File, error)` is
  `RenderConfig` with a zero `sdl.Config`.
- [render.go:RenderConfig] Builds `sdl.BuildConfig(m, cfg)` and calls
  `RenderSurface`.
- [render.go:RenderSurface] `RenderSurface(m, s *sdl.Surface, outPath,
  outPkg, cfg)` writes one file per `s.Types`, plus `noder_gql.go` when
  `node=on`. Files are sorted by path.
- [render.go:RenderEnums] The `only=enums` path: enum marshalers for the
  entities `sdl.Enums` returns.
- What each file emits:
  - [conn.go:(*renderer).writeConnection] `XConnection`, `XEdge` and the
    `<entity>Type gqlgraph.Type` description.
    [conn.go:(*renderer).writePaginate] `XPaginateOption`, `WithXOrder`,
    `WithXFilter`, and `(*E).PaginateQuery`, which calls
    `gqlgraph.Paginate`.
  - [edge.go:(*renderer).writeEdges] One method per edge: `gqlgraph.EdgeOne`,
    `gqlgraph.EdgeList` or a connection.
  - [enum.go:(*renderer).writeEnum] `MarshalGQL` and `UnmarshalGQL` on
    velox-gen's enum type, and `type <Name> = <GoType>` when `graphql.Type`
    renames the enum.
  - [order.go:writeOrder] `XOrder` and the `XOrderField` enum.
  - [where.go:writeWhere] `XWhereInput` with `Pred(ctx)` and
    `Predicate(ctx)`, and its `gqlgraph.WhereField` table.
  - [input.go:writeMutations] `CreateXInput` and `UpdateXInput` with
    `Setters()`, which ends in `gqlgraph.Validate`.
  - [node.go:nodeFile] `Noder`, `NodeTypes`, `NodeOption`, `WithNodeType`,
    `WithFixedNodeType`, `ResolveNode` and `ResolveNodes`.
- [file.go:file] One Go file being written. [file.go:formatFiles] gofmts
  all files in parallel.

## Invariants
- [render.go:RenderSurface] [render.go:RenderEnums] An empty `outPkg` is an
  error. [render.go:surfaceFiles] Every type's entity needs a `Label` and
  `Handles`.
- [render.go:declare] Every generated Go name is declared once. A clash
  with another generated name, or with a name velox-gen reserves
  ([render.go:reserve]), is an error.
- [file.go:finish] Imports are sorted. Two imports that would share one name
  are an error. Every file references `veloxgql.GeneratedCodeIsVersion31`.
- [file.go:formatFiles] A gofmt failure is reported as a generator bug,
  first in file order. [render.go:RenderSurface] Files are formatted before
  the render error is returned.
- [conn.go:checkTerm] [conn.go:converts] Ordering and keyset paging are
  refused on a field whose type cannot be a cursor value, or whose Go type
  does not convert to it.
- [edge.go:nilKey] [edge.go:writeEdge] An edge needs a one-column key. A
  to-many edge whose key is on the owner's row is refused.
- [enum.go:writeEnum] Nothing is emitted for an application's own or a
  shared enum. The constants velox-gen declares must equal the values.
- [where.go:whereField] [where.go:writeWhere] Predicates must be in
  gqlgraph's order. Fields that differ only by case or underscores are
  refused, and so are fields named `Pred` or `Predicate`.
- [input.go:writeInput] Input fields that collide under gqlgen's matching
  are refused, and so are fields named `Setters` (or `String` and
  `GoString` when a field is sensitive). Sensitive values are left out of
  `String`. [input.go:setters.setNull] Only a nillable field can be
  cleared. [input.go:writeSetters] A clear field wins over its value. Edge
  setters run Clear, then Remove, then Add.
- [render.go:qualify] Locals that clash with an import name get a renamed
  import.

## Side Effects
- None outside the process. Files are built in memory and returned as
  `plugin.File`. [file.go:formatFiles] starts goroutines and rewrites
  `Content` in place.

## Verification
- Run: `cd contrib/graphql && go test ./internal/gogen/...` (golden files
  update with `-update`).
