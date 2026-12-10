# scripts/covfloor

## Overview
A command that merges Go coverage profiles from several modules and checks
each package's statement coverage against a floors file. `ci-local.sh --full`
and CI run it.

## Interface
- `go run ./scripts/covfloor [-floors file] cover-*.out` (`[main.go:main]`).
  `-floors` defaults to `scripts/coverage-floors.txt`. With no profile
  argument it prints usage and exits 2.
- Floors file: one `<import path> <percent>` per line, `#` comments
  (`[main.go:parseFloors]`).
- Exit 0 clean, 1 coverage problems, 2 usage or malformed input
  (`[main.go:main]`).

## Invariants
- A package below its floor, a package without a floor, and a floor for a
  package absent from every profile are all problems; all are reported
  (`[main.go:check]`).
- Profiles merge by block, so a block covered in any profile is covered
  (`[main.go:mergeProfiles]`).
- A package under a `testdata` directory, a test's fixture, is left out
  and needs no floor (`[main.go:fixture]`).
- Percent must be 0..100, and a package may appear only once
  (`[main.go:parseFloors]`).

## Side Effects
- Reads the floors and profile files. `run` writes the summary line to
  stdout; `main` writes each problem and the "N problem(s)" line to stderr
  (`[main.go:run]`, `[main.go:main]`).

## Verification
- Run: `go test ./scripts/...` (from the repo root)
