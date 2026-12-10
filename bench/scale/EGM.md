# bench/scale

## Overview
Command `scale` (root module) generates an app of n velox schemas and s
services and measures cold build, schema-edit regenerate and rebuild, service
binary size and linker peak memory as ratios to a reference build. With
`-check` it compares results to `thresholds.json`. `scripts/scale-check.sh`
runs it.

## Interface
- Flags `-n` (default 500, a multiple of 10), `-s` (default 100), `-graphql`,
  `-m2m`, `-through`, `-check FILE`, `-json` (`[main.go:main]`).
- `[main.go:report]` fields: `cold_build_x`, `schema_edit_rebuild_x`,
  `service_binary_mb`, `link_peak_mb`, plus reference and wall/CPU seconds.
- `[thresholds.json]` keys `"500@darwin/arm64"`, `"500-graphql@darwin/arm64"`,
  `"500@linux/amd64"` and `"500-graphql@linux/amd64"`; the key is
  `[main.go:platformKey]`, `[main.go:thresholdsKey]` with the host's
  GOOS/GOARCH. thresholdsKey also appends `-m2m<k>` and `-through`, but the
  many-to-many probe has no thresholds, so `-check` exits 3 on such a run.

## Invariants
- Rejects n < 10, n not a multiple of 10, s < 1, m2m outside 0..n/5, and
  `-through` without `-m2m` (`[main.go:run]`).
- Fails if the reference build measured no CPU, or if velox-gen or go build
  fails (`[main.go:run]`).
- `-check` fails on a value over its maximum, a missing key, a threshold
  that is not a JSON number, an unknown measurement, or a measurement
  without a threshold; keys starting with `_` are comments
  (`[main.go:check]`).
- Thresholds were measured at `-p=2`, which `scripts/scale-check.sh` sets
  (`[main.go:package main]`).
- Exit 2 on a run error, 1 when `-check` finds problems, 3 when the file has
  no thresholds for the key on this platform (`[main.go:main]`).

## Side Effects
- Creates and removes a `velox-scale-*` temp dir; builds velox-gen from this
  repo and runs it in the app; runs `go build -toolexec` with a fresh
  GOCACHE, `GOPROXY=off`, `GOWORK=off` (`[main.go:run]`).
- Prints the report to stdout and problems to stderr (`[main.go:main]`).

## Verification
- Run: `go test ./bench/scale/...` (from the repo root)
