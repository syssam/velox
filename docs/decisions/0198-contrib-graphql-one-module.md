# 0198. contrib/graphql stays one module

- Status: accepted, 2026-12-10.

## Context

The module `contrib/graphql` holds the annotation package, which users'
schema packages import, beside the `veloxgql` runtime, the `velox-graphql`
plugin and their tests. Its go.mod requires gqlgen, gqlparser, the fork
`github.com/syssam/graphql-go` at a pseudo-version, pgx and modernc sqlite.
The annotation package imports only the standard library and
`velox/schema` (`TestAnnotationsImportOnlySchema`). The question was
whether a schema package that imports it drags the rest into the user's
module, and whether nested modules for the heavy parts would stop that.
Module paths become permanent at v1.0.0, so the layout is chosen now.

## Measurement

A consumer module with one package importing `velox/schema`,
`velox/schema/field` and `contrib/graphql`. The root and `contrib/graphql`
were served at v1.0.0 from a file GOPROXY built from this tree, the
`replace` lines dropped as they are in a published module; every other
module came from the local module cache. Each run started from an empty
GOMODCACHE. "Split" served a `contrib/graphql` whose go.mod requires only
the root, the minimum a split could reach.

| | today | split |
|---|---|---|
| go.mod require lines | 2 | 2 |
| go.sum lines | 4 | 4 |
| zips fetched by tidy, build, vet, `go mod download` | 2 | 2 |
| go.mod files fetched by them | 2 | 2 |
| `go list -m all` | 30 | 21 |
| `go mod graph` edges | 48 | 25 |

Go 1.17's pruned module graph does the work. The consumer reads the go.mod
of the modules it requires and nothing deeper unless a package it builds
needs it. The nine extra modules (gqlgen, gqlparser, the graphql-go fork,
`x/mod`, gorilla/websocket, golang-lru, mapstructure, levenshtein,
sosodev/duration) appear only in the listed graph, and raise MVS minimums
there: `x/text` is selected at v0.42.0 against the root's v0.41.0. Nothing
is downloaded, compiled or checksummed for them. pgx and sqlite are in
the graph through the root already.

## Decision

`contrib/graphql` stays one module. No nested module for `veloxgql` or the
plugin.

- The split changes no file the user commits and no download.
- Every user of the annotations also requires the rest. The plugin runs
  as a `tool` of the user's module and imports gqlparser. Its output
  serves a gqlgen or graphql-go server, `only=enums` output (0068)
  included, and that server links the engine and `veloxgql/gqlgenx` or
  `veloxgql/graphqlgo`. Those bring the nine modules back into the same
  graph. (`veloxgql` and `veloxgql/gqlgraph`, which generated code
  imports, link neither engine.)
- A split costs a module per path: a tag each, a `replace` each in the
  tree, its own tidy, lint, test and coverage lanes, and a require of the
  annotation module from the plugin across a boundary that `internal/`
  packages cannot cross.

## Consequences

- The annotation package keeps its import rule, pinned by
  `TestAnnotationsImportOnlySchema`. That rule, not the module boundary,
  keeps a schema package's compile and velox-gen's load small.
- `go list -m all` of an application lists the graphql-go fork at a
  pseudo-version even when it serves with gqlgen. Tagging the fork (it
  has no tags; its path has no major suffix, so any v0 or v1 tag) gives a
  readable version. A separate module for `veloxgql/graphqlgo` alone would
  take the fork out of a gqlgen user's graph; it fetches nothing today, so
  it is not done.
- The same pruning holds for `contrib/veloxotel`: pgx and the OTel SDK are
  imported by its tests only, so a user lists them and fetches neither.
- The root's three drivers are different. `cmd/velox-gen` imports pgx,
  go-sql-driver/mysql and modernc sqlite for its migrate commands, so
  `go tool velox-gen` builds all three for every user. The root package,
  `schema` and `migrate` import none of them.
