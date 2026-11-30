# generate

## Overview
Package `generate` runs velox-gen's generate step from Go: a program (for
example a `go:generate` driver) calls `Run` with a `Config` in place of
velox-gen's flags. It is a thin facade over `internal/genrun`, and it also
accepts in-process plugins.

## Interface
- `[generate.go:Config]` with fields `Schema` (default `./veloxschema`),
  `Out` (default `./veloxgen`), `Package`, `Files`, `Plugins`, `Check`, `Env`,
  `Stdout`, `Stderr`.
- `[generate.go:Plugin]` with fields `Tool`, `Options`, and
  `Run func(context.Context, *plugin.Request) (*plugin.Response, error)`.
- `[generate.go:Result]` with fields `Written`, `Removed`, `Stale`, `Warnings`.
- `[generate.go:Run]` `Run(ctx, dir string, cfg Config) (Result, error)`.
- `[generate.go:ErrStale]` and `[generate.go:ErrInterrupted]`, aliases of the
  `internal/genrun` errors.

## Invariants
- A `Plugin` with an empty or blank `Tool` fails `Run` before anything runs
  (`[generate.go:Run]`).
- With `Check` set, `Run` writes nothing and returns `ErrStale` when
  `Result.Stale` is not empty (`[generate.go:Config.Check]`).
- `Run` writes nothing when any step fails, undoes a write that fails part-way,
  and touches only files that start with velox-gen's header
  (`[generate.go:Run]` doc, implemented in `internal/genrun`).
- An in-process `Plugin.Run` response is checked as a tool's response, except
  for its `Protocol` (`[generate.go:Plugin.Run]`).

## Side Effects
- Starts `go list` and `go tool <Tool>` processes, and builds and runs a
  program that loads the schema (`[generate.go:Run]` doc, via
  `internal/genrun`).
- Writes, rewrites and removes generated files below `Out` and `Files`;
  prints written paths to `Stdout` and warnings to `Stderr`
  (`[generate.go:Config]`).
- Holds SIGINT and SIGTERM while it writes (`[generate.go:ErrInterrupted]`).

## Verification
- Run: `go test ./generate/...` (from the repo root)
