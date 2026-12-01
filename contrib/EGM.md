# contrib

## Overview
Optional integrations for velox, each in its own Go module with its own
go.mod. Check each one from its own directory. `contrib/graphql` is the
GraphQL support: the schema annotations, the `velox-graphql` velox-gen
plugin that writes the SDL and the Go code, and the `veloxgql` runtime with
adapters for gqlgen and github.com/syssam/graphql-go.
`contrib/veloxotel` is OpenTelemetry tracing and metrics for velox
statements and transactions. Both depend on the root module
`github.com/syssam/velox`. Neither depends on the other.

## Subdirectories & Boundaries
- graphql: [./graphql/EGM.md](./graphql/EGM.md) - Module
  `github.com/syssam/velox/contrib/graphql`.
  - Annotations (`graphql.Annotation`, named "graphql") that a schema
    imports. They pull in only the standard library and `velox/schema`.
  - [cmd/velox-graphql](./graphql/cmd/velox-graphql/EGM.md) and
    [graphqlgen](./graphql/graphqlgen/EGM.md) answer velox-gen's plugin
    protocol (JSON request in, files out) through
    [internal/gqlplugin](./graphql/internal/gqlplugin/EGM.md).
    [internal/sdl](./graphql/internal/sdl/EGM.md) and
    [internal/gogen](./graphql/internal/gogen/EGM.md) render the SDL and Go
    from one `sdl.Surface`, so they cannot drift.
  - [veloxgql](./graphql/veloxgql/EGM.md) is the engine-neutral runtime:
    cursors, scalars, error codes and `Limits`.
    [gqlgraph](./graphql/veloxgql/gqlgraph/EGM.md) is what generated code
    calls: paging, batched edges, nodes and where filters.
    [gqlgenx](./graphql/veloxgql/gqlgenx/EGM.md) and
    [graphqlgo](./graphql/veloxgql/graphqlgo/EGM.md) adapt it to an engine
    and register a reader in
    [internal/gqlcore](./graphql/veloxgql/internal/gqlcore/EGM.md) when
    linked. The cost model is in
    [internal/cost](./graphql/veloxgql/internal/cost/EGM.md). The request
    bounds are in gqlgenx's
    [internal/request](./graphql/veloxgql/gqlgenx/internal/request/EGM.md).
- veloxotel: [./veloxotel/EGM.md](./veloxotel/EGM.md) - Module
  `github.com/syssam/velox/contrib/veloxotel`. `Option(Config)` returns
  one velox option of `Around`, `TxAround` and optional SQL-comment hooks
  that emit statement and `velox.tx` spans and four metrics. It uses the
  OpenTelemetry API only and records no error text and no argument values.

## Cross-module boundaries
- The plugin speaks velox-gen's plugin protocol (`velox/plugin`,
  `plugin.Supports{Protocol: 2, Model: 3}`). velox-gen writes the files it
  returns.
- Generated code imports `veloxgql` and `gqlgraph` from this module. It
  also imports the root `github.com/syssam/velox` and
  `github.com/syssam/velox/untyped`. Compatibility follows
  `veloxgql.GeneratedCodeIsVersion33`, not semantic versioning.
- veloxgql's limits live on the `velox.DB` (`veloxgql.WithLimits`). The
  runtime reads through velox's untyped `Table` and `TableQuery`, under the
  DB's policies, except for the node type lookup and foreign-key ID
  filters.

## Verification
- Run: `cd contrib/graphql && go test ./...`
- Run: `cd contrib/veloxotel && go test ./...`
