# scripts

## Overview
Shell tooling for velox's local CI mirror (`ci-local.sh`, `ci-changes.sh`),
the inner-loop checker (`quick.sh`), release tagging (`release.sh`), and
build-cost and benchmark checks (`scale-check.sh`, `bench-compare.sh`). It
also holds a gqlgen-latest compatibility check, coverage floors, the
CI-database compose file and a revive config.

## Interface
- `ci-local.sh [--full]`: the merge gate, or everything; env
  `VELOX_CI_GROUPS`, `VELOX_CI_JOBS`, `VELOX_CI_KEEP_GOING`,
  `VELOX_CI_MATRIX` (`[ci-local.sh]`). `VELOX_CI_POSTGRES_IMAGE` names
  another PostgreSQL image for the compose file, and `VELOX_CI_MATRIX=1`
  uses it for the PostgreSQL 14 rerun (`[docker-compose.ci.yml]`).
- `ci-changes.sh BASE | --files` takes one argument and prints the touched
  groups (`graphql`, `otel`, `bench`). `BASE` reads `git diff` against that
  ref; `--files` reads the changed paths from stdin (`[ci-changes.sh]`).
- `quick.sh [-all] [-race] [-long] [-lint]`: changed modules, SQLite only
  (`[quick.sh]`).
- `release.sh root|contrib|dev vX.Y.Z[-pre]` tags and prints push commands;
  it never pushes (`[release.sh]`).
- `scale-check.sh [args]` runs `bench/scale -check
  bench/scale/thresholds.json` (`[scale-check.sh]`).
- `bench-compare.sh [-update]` compares the `bench/baseline` files with
  benchstat (`[bench-compare.sh]`).
- `gqlgen-latest.sh` builds against the latest gqlgen in a temp copy
  (`[gqlgen-latest.sh]`).
- Configs: `coverage-floors.txt`, `docker-compose.ci.yml`, `revive.toml`.
- Child contract: [`./covfloor/EGM.md`](./covfloor/EGM.md) - coverage floor
  checker.

## Invariants
- `ci-local.sh` must run the same commands as `.github/workflows/ci.yml`,
  checked by `TestCILocalMirrorsCI` (`[internal/repocheck/ci_test.go]`). A new
  fuzz target goes in both.
- `docker-compose.ci.yml` pins the same `postgres` and `mysql` image digests
  as `ci.yml`, checked by `TestCIComposeImagesMatchCI`
  (`[internal/repocheck/ci_test.go]`).
- `ci-local.sh` uses one compose project, `velox-ci`, and tears it down on
  exit, so two runs at once collide (`[ci-local.sh]`).
- `ci-local.sh` is fail-fast unless `VELOX_CI_KEEP_GOING=1`, and requires Go
  1.27 (`[ci-local.sh]`).
- `revive.toml` must match `.golangci.yml`'s revive section, checked by
  `TestReviveConfigsAgree` (`[revive.toml]`).
- Each coverage floor is the measured figure minus 1.0, and a new package
  needs a line (`[coverage-floors.txt]`).
- `scale-check.sh` builds at `-p=2` unless set; an over-threshold result fails
  on a platform with thresholds (darwin/arm64, linux/amd64) and a platform
  with none is a warning (`[scale-check.sh]`).
- `release.sh` needs a clean tree and a semver version, and refuses every
  `v0` version before its step runs: the checksum database holds another
  project's v0.1.0 to v0.3.0 of the module path (`[release.sh]`,
  [../internal/repocheck/release_test.go:TestReleaseRefusesV0]). A failed
  `contrib` or `dev` step puts contrib and examples back as they were
  ([../internal/repocheck/release_test.go:TestReleaseFailedStepLeavesTreeClean]).

## Side Effects
- `ci-local.sh` starts PostgreSQL 18 (127.0.0.1:55432) and MySQL 8.4
  (127.0.0.1:53306) in Docker and creates lane databases. It runs
  `go mod tidy` and downloads modules, writes `cover-*.out` and `bin/` at the
  repo root, and regenerates `examples/graphql/graph` (`[ci-local.sh]`,
  `[docker-compose.ci.yml]`).
- `release.sh` creates git commits and annotated tags and edits contrib and
  examples `go.mod` (`[release.sh]`).
- `bench-compare.sh -update` overwrites `bench/baseline/*.txt`
  (`[bench-compare.sh]`).
- `gqlgen-latest.sh` copies the tree to a temp dir and fetches modules
  (`[gqlgen-latest.sh]`).

## Verification
- Run: `bash scripts/ci-local.sh` (merge gate) or `scripts/quick.sh`;
  `go test ./scripts/...` for `covfloor`
