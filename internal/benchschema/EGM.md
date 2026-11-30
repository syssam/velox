# internal/benchschema

## Overview
Builds the SQLite tables of `bench/scale`'s generated schemas, for benchmarks
of `migrate.Create` and `veloxtest.Open`.

## Interface
- `Tables(n, wide) *migrate.Schema` returns tables `e0s`..`e<n-1>s` [benchschema.go:Tables].

## Invariants
- Tables come in groups of ten. Each table but a group's head refers to the one before it through `prev_id` [benchschema.go:Tables].
- A head `e<10g>s` with g > 0 refers through `up_id` to the head of group (g-1)/2, so the heads form a binary tree. `e0s` refers to nothing [benchschema.go:Tables].
- With `wide`, each table has 33 columns, up to six secondary indexes (two partial) and two checks [benchschema.go:Tables].

## Side Effects
- None (builds an in-memory model).

## Verification
- Run: `go test ./internal/benchschema/...`
