# internal/buildcost

## Overview
Measures what a build costs: CPU seconds of a command and the children it
reaped, the linker's peak memory (through a `-toolexec` wrapper), and a
reference build to compare against. Shared by `bench/scale` and
`bench/compare`.

## Interface
- `CPUSeconds(*exec.Cmd)` returns user plus system time of a waited command and its reaped children [buildcost.go:CPUSeconds].
- `WriteReference(dir)` and `BuildReference(dir, cache, wrapper)` write and cold-build the reference module `ref` [buildcost.go:WriteReference] [buildcost.go:BuildReference].
- `BuildWrapper(path)` builds the `-toolexec` program [buildcost.go:BuildWrapper].
- `PeakMB(file)` returns the largest recorded peak, in MB [buildcost.go:PeakMB].
- `LinkMemEnv = "VELOX_LINKMEM"` [buildcost.go:LinkMemEnv].

## Invariants
- The wrapper appends one line of bytes per link to `$VELOX_LINKMEM`. `PeakMB` skips lines that are not numbers [buildcost.go:PeakMB].
- The wrapper exits with the wrapped tool's exit code, or 1 when the tool did not start [buildcost.go:BuildWrapper].
- `BuildReference` sends its own linker peak to its own `linkmem.txt`, not the application's [buildcost.go:BuildReference].

## Side Effects
- Writes module files and runs `go build` with `GOCACHE=<cache>`, `GOFLAGS=`, `GOPROXY=off`, `GOWORK=off` [buildcost.go:BuildReference].
- `BuildWrapper` creates and removes a temp directory (`velox-linkmem-*`) and writes a binary at `path` [buildcost.go:BuildWrapper].

## Verification
- Run: `go test ./internal/buildcost/...`
