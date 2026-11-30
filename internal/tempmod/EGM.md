# internal/tempmod

## Overview
Writes temporary Go modules that build offline against this repository.
Used by build-cost tests, `bench/scale`, `bench/compare`, `cmd/velox-gen`,
`generate`, `contrib/graphql`, `internal/codegen` and `internal/repocheck` tests.

## Interface
- `Write(dir, repo, files)` creates module `example.com/tmp`, which requires velox through a `replace` to `repo` [tempmod.go:Write].
- `WriteGraphQL(dir, repo, files)` also requires `contrib/graphql` and declares `velox-gen` and `velox-graphql` as tools [tempmod.go:WriteGraphQL].
- `Go(dir, args...)` runs `go` offline and returns its combined output [tempmod.go:Go].
- `GoFlags(extra)` appends `extra` to the user's `GOFLAGS` [tempmod.go:GoFlags].
- `Hint(out)` explains a module-cache miss under `GOPROXY=off` [tempmod.go:Hint].

## Invariants
- Requirements resolve from the module cache only. Nothing is fetched [tempmod.go:Go].
- `files` is not modified [tempmod.go:Write].
- `Go` runs the `go` found on PATH, the toolchain that runs the caller [tempmod.go:Go].

## Side Effects
- Creates directories and files under `dir`, and reads `go.sum` files from `repo`: `Write` reads the root's, `WriteGraphQL` also `contrib/graphql`'s [tempmod.go:Write] [tempmod.go:WriteGraphQL].
- `Write` runs `go mod tidy` after writing the files. `WriteGraphQL` runs `go mod tidy -e` and then `go list -deps ./...` [tempmod.go:write] [tempmod.go:WriteGraphQL].
- Runs `go` with `GOFLAGS=<user> -mod=mod`, `GOPROXY=off`, `GOWORK=off` [tempmod.go:Go].

## Verification
- Run: `go test ./internal/tempmod/...`
