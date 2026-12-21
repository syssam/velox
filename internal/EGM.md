# internal

## Overview
Packages that only this repository's modules may import. Go's internal rule
covers every module under the repo root, so `contrib/*` and `bench/*` can
import them too. They fall into five groups:

- **Runtime**: the non-generic engine and what it runs statements through.
- **Generator**: velox-gen's loader, model, renderer and writer.
- **DDL agreement**: names and spellings shared byte for byte by the
  generator and `migrate`.
- **Test fixtures**: generated and hand-written models, fake executors, env
  helpers.
- **Build tooling**: handle generation, build-cost measurement, temp modules.

Test-only directories (`apitest`, `integration`, and the tests of
`repocheck`) hold no non-test code apart from `repocheck`'s package doc.
They have no contract of their own here. `apitest/fixture` and
`cmd/handlegen` are linked directly instead of through intermediate blueprints
for `apitest/` and `cmd/`.

## Subdirectories & Boundaries

### Runtime
- engine: [./engine/EGM.md](./engine/EGM.md): everything non-generic under the root API (statements, rendering, policies, scope, loading, routing, transactions, errors). It has its own contract, maintained separately.
- conn: [./conn/EGM.md](./conn/EGM.md): the `Executor`/`Rows`/`Tx` interfaces and the `database/sql` executor, including the dedicated-connection `BeginOnConn` and the SQLite time wrapper.
- dberr: [./dberr/EGM.md](./dberr/EGM.md): reads pgx, MySQL and SQLite driver errors without importing the drivers (constraints, locks, retryable failures, rolled-back commits, codes).
- filterent: [./filterent/EGM.md](./filterent/EGM.md): `Entity`, which the root aliases as `velox.FilterEntity`. It reads metadata only.

### Generator
- codegen: [./codegen/EGM.md](./codegen/EGM.md): schema package to `Graph` (`Load`, `Build`, rules), behaviour checks, `Lower` to `Out`, `Render` to files, `Tables`, `PluginModel`. Its test fixtures `internal/{errors,other,sch}` are covered there.
- codegen/loadjson: [./codegen/loadjson/EGM.md](./codegen/loadjson/EGM.md): the versioned JSON model (`Version = 11` [codegen/loadjson/loadjson.go:Version]) passed from `schema/load` to velox-gen.
- genrun: [./genrun/EGM.md](./genrun/EGM.md): velox-gen's generate. It runs plugins over `go tool` and writes all or nothing with signal holding, and reports stale files.
- buildinfo: [./buildinfo/EGM.md](./buildinfo/EGM.md): the velox-gen version string.

### DDL agreement
- ddl: [./ddl/EGM.md](./ddl/EGM.md): name caps (`Cap`, `Symbol`, `PostgresName`), migration helper names, type normalisation, enum spellings and parsers.

### Test fixtures
- testmodel: [./testmodel/EGM.md](./testmodel/EGM.md): generated test entities. Its `schema/`, `kind/` and `actor/` children are covered there.
- testbind: [./testbind/EGM.md](./testbind/EGM.md): the generated `Bind` entity with every column type. Its `schema/` and `bindtype/` children are covered there.
- apitest/fixture: [./apitest/fixture/EGM.md](./apitest/fixture/EGM.md): hand-written descriptors, policy, hook and interceptor helpers, and JSON and soft-delete fixtures.
- fakeconn: [./fakeconn/EGM.md](./fakeconn/EGM.md): a scripted, recording in-memory `conn.Executor`.
- dbenv: [./dbenv/EGM.md](./dbenv/EGM.md): test database variables, which fail instead of skip under `VELOX_ITEST_REQUIRE=1`.
- testrepo: [./testrepo/EGM.md](./testrepo/EGM.md): a stand-in repository layer for `WithCallerSkip` tests.
- benchschema: [./benchschema/EGM.md](./benchschema/EGM.md): SQLite tables of `bench/scale` schemas for benchmarks.
- repocheck: [./repocheck/EGM.md](./repocheck/EGM.md): repository invariants (API snapshot, CI mirror, README quick start, handles, godoc).

### Build tooling
- handlegen: [./handlegen/EGM.md](./handlegen/EGM.md): generates the root's `handles.go`.
- cmd/handlegen: [./cmd/handlegen/EGM.md](./cmd/handlegen/EGM.md): the `go generate` command that writes `handles.go`.
- buildcost: [./buildcost/EGM.md](./buildcost/EGM.md): CPU and linker peak-memory measurement through a `-toolexec` wrapper.
- tempmod: [./tempmod/EGM.md](./tempmod/EGM.md): offline temporary modules that build against this repo.

## Cross-Package Invariants
- `codegen` and `migrate` must spell names, types and enums identically. Both go through `ddl` [ddl/name.go:capName] [ddl/types.go:NormalizeType].
- The loader's JSON model version must match on both sides: `schema/load` writes `loadjson.Version`, and `codegen` refuses any other [codegen/load.go:decodeModel].
- `testmodel`, `testbind` and the root `handles.go` are generated and committed. Regenerate them after generator or schema changes; repo tests check for staleness [handlegen/handlegen.go:Generate].
- A change to generated code's shape bumps `codegen.GeneratedCodeVersion` [codegen/out.go:GeneratedCodeVersion].
- `dberr` and `conn` import no database driver, so velox stays driver-agnostic. `conn` detects pgx by its type path [dberr/dberr.go:package doc] [conn/colscan.go:PgxStdlib].

## Verification
- Run: `go test ./internal/...` from the repo root
