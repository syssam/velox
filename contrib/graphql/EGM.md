# graphql

## Overview
The Go module `github.com/syssam/velox/contrib/graphql`. Its root package
holds only the annotations that shape the GraphQL schema velox generates. A
schema package imports it, so it imports only the standard library and
`velox/schema`. The module also holds the `velox-graphql` plugin, which
writes the SDL and `*_gql.go` files, and the `veloxgql` runtime with its
adapters for gqlgen and graphql-go.

## Interface
- [annotation.go:Annotation] The one annotation type, named "graphql"
  ([annotation.go:Annotation.Name]). Its JSON field names are the contract
  with the plugin. [annotation.go:Annotation.Merge] combines the
  annotations of one element. [annotation.go:Annotation.HasQueryField]
  reports a root Query field.
- Constructors: [annotation.go:Skip] with [annotation.go:SkipMode]
  (`SkipType`, `SkipEnumField`, `SkipOrderField`, `SkipWhereInput`,
  `SkipMutationCreateInput`, `SkipMutationUpdateInput`, `SkipAll`);
  [annotation.go:Type]; [annotation.go:QueryField];
  [annotation.go:RelayConnection]; [annotation.go:Mutations] with
  `MutationCreate` and `MutationUpdate`; [annotation.go:MultiOrder];
  [annotation.go:DefaultOrder] with `Asc` and `Desc`;
  [annotation.go:FieldName]; [annotation.go:OrderField];
  [annotation.go:OrderUnguarded]; [annotation.go:OrderVia];
  [annotation.go:Resolvers] with [annotation.go:Map];
  [annotation.go:WhereOps] with the [annotation.go:WhereOp] bits and groups
  (`OpsEquality`, `OpsComparison`, `OpsSubstring`, `OpsCaseFold`,
  `OpsString`, `OpsNullable`, `OpsJSONArray`, `OpsAll`, `OpsDefault`,
  `OpsNone`, ...);
  [annotation.go:WhereEdge]; [annotation.go:WhereInput];
  [annotation.go:EnableWhereInputs]; [annotation.go:WhereInputEdges];
  [annotation.go:Connection]; [annotation.go:MaxList];
  [annotation.go:CreateInput]; [annotation.go:UpdateInput];
  [annotation.go:CreateDefault]; [annotation.go:EnumValues];
  [annotation.go:Directives] with [annotation.go:NewDirective] and
  [annotation.go:Deprecated].
- The value types the constructors take or return: [annotation.go:Directive],
  [annotation.go:ViaOrder] (an `OrderVia` entry),
  [annotation.go:ResolverMapping] with [annotation.go:ResolverMapping.Name]
  and [annotation.go:ResolverMapping.WithComment], and
  [annotation.go:MutationKind].
- [doc.go:package graphql] The user guide: plugin options, where each
  annotation applies, directives, mutation inputs, batching, cost limits,
  gqlgen.yml and graphql-go setup, and the supported gqlgen versions.
- Children:
  - [cmd](./cmd/EGM.md) - the `velox-graphql` plugin executable.
  - [graphqlgen](./graphqlgen/EGM.md) - the plugin run in the calling
    process.
  - [internal](./internal/EGM.md) - option handling, SDL and Go
    generation.
  - [veloxgql](./veloxgql/EGM.md) - the runtime that generated code binds
    to, with the `gqlgraph`, `gqlgenx` and `graphqlgo` packages.

## Invariants
- [annotation.go:Annotation.Merge] Panics on another annotation's type.
  Bitmasks and bool flags are ORed. Lists are concatenated, with the other's
  entries first. Resolvers (by field name, the receiver's mapping wins),
  `WhereInputEdges` names and mutation kinds are de-duplicated. The
  `EnumValues` maps are united, and the receiver wins a shared key. The
  receiver's non-zero strings and `MaxList`, and its non-nil pointers and
  `CreateDefault`, win.
- [annotation.go:QueryField] Panics with more than one name.
- [annotation.go:Skip] With no argument it means `SkipAll`.
  [annotation.go:Mutations] With no argument it means both kinds.
  [annotation.go:WhereOps] With no argument it records `OpsDefault`, which
  the plugin replaces with the type's defaults.
- [annotation.go:CreateDefault] A NaN or Inf float is stored as a string,
  so the plugin refuses it.
- The plugin enforces where annotations may go ([`sdl`](./internal/sdl/EGM.md)
  `rules.go`), not this package.
- Generated code and the runtime fail to compile together when their
  versions differ (`veloxgql.GeneratedCodeIsVersionN`).

## Side Effects
- None in the root package. The plugin's I/O is on stdin and stdout, plus
  reads of go.mod and the gqlgen configuration under `engine=gqlgen` (see
  [cmd/velox-graphql](./cmd/velox-graphql/EGM.md)). The runtime's effects
  are database reads and transactions and adapter registration at link
  time (see [veloxgql](./veloxgql/EGM.md)).

## Verification
- Run: `cd contrib/graphql && go test ./...`
