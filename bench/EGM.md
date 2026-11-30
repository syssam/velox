# bench

## Overview
Benchmark and build-cost tooling. `baseline/` holds committed `go test -bench`
output (not code) that `scripts/bench-compare.sh` compares against (see
`./baseline/README.md`).

## Subdirectories & Boundaries
- compare: [`./compare/EGM.md`](./compare/EGM.md) - own module; compares
  velox's build cost and runtime with veloxe and ent, driven by `run.sh`.
- scale: [`./scale/EGM.md`](./scale/EGM.md) - generates a large schema app and
  checks build-cost ratios against `thresholds.json`.
