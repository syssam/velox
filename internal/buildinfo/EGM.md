# internal/buildinfo

## Overview
Names the velox module a program is built from. Used by `cmd/velox-gen`,
`internal/genrun` and `migrate`.

## Interface
- `Generator()` returns "velox-gen" plus the velox module version, as `velox-gen version` prints it [buildinfo.go:Generator].

## Invariants
- Reports "(devel)" when the build info does not say [buildinfo.go:Generator].
- A dependency on velox replaced by another module takes the replacement's version. A replace by a directory has an empty version, so it reports "(devel)" [buildinfo.go:generator].
- When the program's main module is velox itself, `Main.Version` is the version, unless a dependency entry overrides it [buildinfo.go:generator].

## Side Effects
- Reads the binary's embedded build info [buildinfo.go:Generator].

## Verification
- Run: `go test ./internal/buildinfo/...`
