# bench/compare

## Overview
A separate Go module (package main, command `compare`) that compares velox
with veloxe and ent: build cost (codegen, cold build, schema-edit rebuild,
link memory, binary size) and runtime benchmarks on SQLite and PostgreSQL.
`run.sh` drives the stages; each subcommand is one stage. `veloxe/` only pins a
tool and is never tidied.

## Interface
- `[main.go:main]` subcommands `step`, `build`, `runtime-app`, `summarize`,
  `report`; no or an unknown subcommand prints usage and exits 2.
- `compare step -name -log [-gate] [-gate-wait] [-timeout] -- argv...` runs
  one timed command and logs a JSON line (`[step.go:stepMain]`,
  `[step.go:stepRecord]`).
- `compare build -orm -n -s -run -tools -raw -out` measures one ORM at one
  size and writes a `buildReport` JSON (`[build.go:buildMain]`,
  `[build.go:buildReport]`).
- `compare runtime-app -orm -tools -dir` writes one ORM's runtime benchmark
  app (`[runtime.go:runtimeAppMain]`).
- `compare summarize -results DIR -out FILE [-partial] [-config k=v]` folds
  raw results into `summary.json` (`[summary.go:summarizeMain]`).
- `compare report -summary FILE` writes Markdown tables and "Where velox loses"
  to stdout (`[report.go:reportMain]`).
- ORMs: velox, veloxe, ent; variant `veloxpgx` (`[orm.go:orms]`,
  `[orm.go:runtimeVariants]`).
- `run.sh` takes no arguments and reads `COMPARE_*` env vars (`SMOKE`,
  `SIZES`, `RUNS`, `SERVICES`, `BENCH_COUNT`, `BENCHTIME`, `GATE`, `STEPS`,
  `PGX`, `RESULTS`, timeouts) (`[run.sh]`).

## Invariants
- `measureBuild` requires n a multiple of 10 (>= 10) and services >= 1. It
  fails if the cold build hit the cache, if the schema edit reran no generated
  build action, or if the reference build measured no CPU
  (`[build.go:measureBuild]`).
- Ratios (`*_x`) are CPU seconds over the mean of two reference builds
  (`[build.go:measureBuild]`).
- Go commands run with `GOPROXY=off`, `GOWORK=off`, `-mod=mod`
  (`[app.go:goEnv]`).
- Reports are written to `.tmp` then renamed (`[build.go:writeBuildReport]`,
  `[summary.go:summarizeMain]`).
- Another ORM beats velox only with a strictly better median; `veloxpgx` never
  counts as a loss (`[summary.go:beaters]`).
- Without `-partial`, every build JSON and bench round must be present and
  valid (`[summary.go:missingResults]`, `[summary.go:summarizeBuild]`).
- A step timeout or SIGINT/SIGTERM kills the command's whole process group
  and records exit -1 (`[step.go:runStep]`).
- `run.sh` requires Go 1.27, docker, and no running `velox-ci` compose
  project (`[run.sh]`).

## Side Effects
- Creates and removes `compare-build-*` temp dirs; spawns
  `go build -toolexec`, generators and `uptime` (`[build.go:measureBuild]`,
  `[app.go:codegen]`, `[step.go:readUptime]`).
- Before the timed codegen, `measureBuild` writes a throwaway `warm` app and
  runs a discarded codegen in it to warm GOCACHE for the ORM's dependencies
  (`[build.go:measureBuild]`).
- Writes action graphs to `-raw`, reports to `-out`, and logs to `-log`
  (`[build.go:measureBuild]`, `[step.go:runStep]`).
- `summarize` runs `sysctl`, `uname`, `go env`, `git` (`[summary.go:probeMachine]`,
  `[summary.go:probeCommit]`). When `sysctl` gives nothing, it reads
  `/proc/cpuinfo` and `/proc/meminfo` instead (`[summary.go:probeMachine]`).
- `run.sh` writes `bench/compare/results/<timestamp>/`. It starts PostgreSQL
  with `docker compose -p velox-ci` (port 55432) and runs `down -v` at the
  end. It runs benchstat with `go run` (`[run.sh]`).

## Verification
- Run: `go test ./...` from `bench/compare/` (own module)
