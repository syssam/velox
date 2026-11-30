# internal/cmd/handlegen

## Overview
The command `go generate .` runs in the module root to write `handles.go`
from [`internal/handlegen`](../../handlegen/EGM.md).

## Interface
- `main` writes `handlegen.Generate()` to `./handles.go` [main.go:main].

## Invariants
- Must run with the module root as its working directory [main.go:main].

## Side Effects
- Writes `handles.go` (mode 0644) in the working directory. Exits through `log.Fatal` on error [main.go:main].

## Verification
- Run: `go generate . && go test ./internal/repocheck -run '^TestHandlesFileIsCurrent$'`
