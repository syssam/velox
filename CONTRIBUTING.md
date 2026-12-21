# Contributing to velox

This page says how the repository is laid out, how to check a change, and what
a change has to keep true. Go 1.27 is required. The database tests need Docker.

## Layout

There are six Go modules, and two more that only pin a tool. A change
that touches more than one is checked in each.

- The root, `github.com/syssam/velox`: the runtime, with `schema`, `migrate`,
  `plugin`, `veloxtype` (the plain data types the root re-exports), `veloxpgx`
  (pgx's native path), `generate` (velox-gen's generate as a Go API),
  `veloxtest` (a test's database with the schema's tables) and
  `cmd/velox-gen`. `bench/` holds the baselines and the
  scale check. `scripts/` holds CI's scripts and their configuration. Under
  `internal/`:
  - The product: the non-generic runtime (`engine`), the executors (`conn`), the
    generator (`codegen`), velox-gen's generate run and its all-or-nothing
    writer (`genrun`), the DDL writer (`ddl`), the reader of the drivers'
    errors (`dberr`), the entity a Filter is called for (`filterent`), the
    writer of the root's `handles.go` (`handlegen`, run by
    `internal/cmd/handlegen`) and the name of the module a program is built
    from (`buildinfo`).
  - The tests: of the public API (`apitest`), against real databases
    (`integration`) and of the repository itself (`repocheck`).
  - What the tests use: the generated models (`testmodel`, `testbind`), a fake
    executor (`fakeconn`), a repository layer for caller capture (`testrepo`),
    temporary modules (`tempmod`), build measurement (`buildcost`), the
    500-schema model of the benchmarks (`benchschema`) and the database
    variables (`dbenv`).
- `contrib/graphql`: the annotations, the `velox-graphql` plugin (its answer
  in `internal/gqlplugin`, and in the process as `graphqlgen`) and the
  `veloxgql` runtime.
- `contrib/veloxotel`: OpenTelemetry tracing and metrics.
- `veloxvet`: the static checks of code that uses velox, as go/analysis
  analyzers, and the `veloxvet` command that runs them as go vet's tool. It
  requires only `golang.org/x/tools`, which the root does not
  (decision 0176). Its tests copy `testdata`'s packages into a temporary
  module that reaches the root through a replace.
- `examples`: the runnable examples. Each has its schema, its generated code and
  its migrations.
- `bench/compare`: the harness that compares velox's build and runtime cost
  with veloxe and ent. CI checks it, and generates and vets a velox app with
  it, but does not run the measurements. `bench/compare/veloxe`
  is a small module beside it that pins veloxe, whose `go.mod` declares this
  module's path. It is not tidied, and a test keeps it at the harness's versions.
- `contrib/graphql/cmd/velox-graphql/testdata/gqlc` pins gqlc, graphql-go's
  generator, for the test that builds an application with it offline. It is
  tidy and never published; the test fails when its graphql-go is not the
  one `contrib/graphql` requires, and CI downloads its graph.

`docs/decisions` records why the code is as it is. `docs/history` holds the specs,
plans and reviews that built it, as written. It is a historical record: nothing
depends on it, and it is not kept up to date. A new design spec goes in
`docs/history/superpowers/specs`, and its plan in
`docs/history/superpowers/plans`; a decision it settles goes in
`docs/decisions`.

velox-gen writes an entity to `<entity>.go`, as ent does, and velox-graphql
to `<entity>_gql.go`. When go build would read `<entity>.go` as a test or as
one system's, such as `ab_test.go` or `server_linux.go`, or it is `velox.go`,
velox-gen writes `<entity>_velox.go` instead (decision 0042).

## The public API

`internal/repocheck/testdata/api.txt` lists every exported name of the public
packages. If `TestPublicAPISnapshot` fails and the change is meant, regenerate it
with `go test ./internal/repocheck -run TestPublicAPISnapshot -update-api`. Read
the diff first: after 1.0, a removed line or a changed signature breaks users.
Before 1.0 nothing is released, so nothing is kept for compatibility.

## Package contracts

Each directory's `EGM.md` is its contract for agents: what it does, its
interface and invariants, each claim citing the code it rests on as
`[file.go:Name]`, and links to its subdirectories' contracts. repocheck keeps
them current: `TestEGMCitations` fails on a cited file or declaration that
no longer exists, `TestEGMVersions` on a `GeneratedCodeIsVersionN` that is
not the declared one, `TestEGMConstValues` on a cited constant's value
that is not the code's, and `TestEGMLinks` on a link to a missing `EGM.md`. A
rename, a move or a version bump updates the contracts that cite it.

## Checks

`scripts/ci-local.sh` is the local mirror of CI. It needs Docker. It has two
levels:

```sh
bash scripts/ci-local.sh          # the merge gate: run it before a local merge
bash scripts/ci-local.sh --full   # everything: run it before any push
```

golangci-lint's `gocognit` refuses a function whose cognitive complexity is
over 40, outside tests and the SQL lexers. Split such a function into helpers
that each do one job. `unparam` refuses a parameter or result no caller
needs, outside tests.

The merge gate is about the ORM. It always runs the root module's gofmt,
tidiness, vet, govulncheck and golangci-lint, the root's tests with `-race`
on PostgreSQL and MySQL, `velox-gen -check` and `verify` on the test models
and the examples, the examples' lint, tests and migrations, the root's fuzz
targets, `scripts/scale-check.sh`, velox's own build cost, and veloxvet's
checks, tests and run over the examples and the root, which must report
nothing. The examples' lint covers `examples/graphql` and `examples/otel`;
their tests run with their groups.

The rest is in three groups, which the merge gate runs only when the change
touches them. The change is every file that differs from the merge base with
`main`, committed or not. `scripts/ci-changes.sh` reads it and prints the
groups:

| Group | Its lanes | Its own files |
|---|---|---|
| `graphql` | `graphql`, `examples_graphql`, `root_graphql`, `scale_graphql`, `gqlgen_latest` | `contrib/graphql/**`, `examples/graphql/**`, `scripts/gqlgen-latest.sh`, `bench/scale/**`, `scripts/scale-check.sh` |
| `otel` | `veloxotel`, `examples_otel` | `contrib/veloxotel/**`, `examples/otel/**` |
| `bench` | `bench_compare`, then `scripts/bench-compare.sh` | `bench/**`, `scripts/bench-compare.sh` |

A group also runs on a change to a package its modules build from, which
`ci-changes.sh` derives with `go list -deps`: a non-test `.go` file in the
directory of such a package, or a file it embeds. `graphql`'s packages are
those of `contrib/graphql`'s and `examples/graphql`'s packages and tests, and
of velox-gen and the root module's public packages, which its tests build in
temporary modules; `otel`'s, those of `contrib/veloxotel` and
`examples/otel`; `bench`'s, those of `bench/compare`, and of velox-gen and
the public packages. The root's `go.mod` and `go.sum` run all three, the
examples' run `graphql` and `otel`, and so does the line that declares
`GeneratedCodeIsVersionN`. A change to the CI itself (`ci.yml`,
`ci-local.sh`, `ci-changes.sh`, `docker-compose.ci.yml`) runs all three. The
header of `scripts/ci-changes.sh` has the rules.

`--full` runs every group, and two checks the merge gate leaves out: the
root's tests with `-coverpkg=./...` and a coverage profile, in place of the
plain run, and the coverage floors after the lanes. Coverage costs the root's
tests little, but the floors need the profile of every module, so they run only
when every group does.

The script starts PostgreSQL 18 and MySQL 8.4 from
`scripts/docker-compose.ci.yml` and sets the database variables below. Then,
one after another, it runs `gofmt` and `go mod tidy -diff` in the root and in
`examples`, and downloads the root's module graph. Each other module's tidy
check runs at the start of its lane. `bench/compare/veloxe` is left out.

The rest runs in lanes, at once, as the jobs of `ci.yml` do. Each lane has a
level: `gate`, `merge` (the merge gate only), `full` (`--full` only) or a
group.

- `root_lint` (gate): `go vet`, govulncheck and golangci-lint v2.14.0 in the
  root.
- `root_test` (merge): the root's `go test -race -count=1`, but for
  `bench/scale`'s two GraphQL tests, which `root_graphql` runs.
- `root_cover` (full): the same, with `-coverpkg=./...` and a coverage profile.
- `fuzz` (gate): the root's eleven fuzz targets.
- `generated` (gate): `velox-gen -check` and `velox-gen verify` on the test
  models, and revive on their generated code.
- `examples` (gate): `go vet`, govulncheck, golangci-lint, revive on the
  generated code, and the tests with a coverage profile, but for
  `examples/graphql` and `examples/otel`.
- `examples_generated` (gate): `velox-gen -check` and `velox-gen verify` on
  every example but `examples/graphql`, and the migrations replay.
- `scale` (gate): `scripts/scale-check.sh`, which runs `bench/scale` against
  `bench/scale/thresholds.json`.
- `graphql` (graphql): the tidy check, `go vet`, govulncheck, golangci-lint, the
  tests with a coverage profile, and its five fuzz targets, in
  `contrib/graphql`.
- `examples_graphql` (graphql): `examples/graphql`'s generated files, its tests,
  and gqlgen's output, which waits for the `examples` lane, whose vet builds
  it.
- `root_graphql` (graphql): `bench/scale`'s GraphQL tests, which build
  velox-graphql's output cold, with a coverage profile of their own.
- `scale_graphql` (graphql): `scripts/scale-check.sh -graphql`.
- `gqlgen_latest` (graphql): `scripts/gqlgen-latest.sh`, which tests
  `velox-graphql` against the newest gqlgen in a copy of the tree.
- `veloxotel` (otel): the tidy check, `go vet`, govulncheck, golangci-lint and
  the tests with a coverage profile, in `contrib/veloxotel`.
- `examples_otel` (otel): `examples/otel`'s tests.
- `veloxvet` (gate): the tidy check, `go vet`, govulncheck, golangci-lint
  and the tests with a coverage profile, in `veloxvet`, then
  `go vet -vettool` with the built `veloxvet` over the examples and the
  root. In `ci.yml` the checks and the run are a step of the `lint` job, and
  the tests a step of the `test` job, whose coverage floors read their
  profile. A read a test or a demo means to fail carries
  `//velox:unbounded-ok`, a zero it means the default to replace
  `//velox:zero-ok`, and an edge setter it means velox to refuse
  `//velox:handle-ok`. The opt-in `locktx` check does not run there.
- `bench_compare` (bench): the tidy check, `go vet`, golangci-lint and
  `go test -race -short` in `bench/compare`, then the velox case of
  `TestGenerateCompiles`, which `-short` skips. The measurements never run
  here.

After the lanes come the finals, one after another: the coverage floors
(full), and then `scripts/bench-compare.sh` (bench), which only reports. It runs
alone, so that its times compare.

Each lane writes its own log. The script prints the level and the groups it
runs, a line as each lane ends, and the whole log of the first lane that
fails; that failure stops the other lanes. The root's tests use the database
`velox`, as in CI. The other lanes with tests each use a database of their own
on the same servers (`velox_examples`, `velox_examples_graphql`,
`velox_examples_otel`, `velox_veloxotel`, `velox_graphql`), as each CI job has
its own containers. The fuzz, scale and gqlgen lanes run at a lower priority.
`VELOX_CI_JOBS=n` runs at most `n` lanes at once; `VELOX_CI_JOBS=1` runs them
one after another. `VELOX_CI_KEEP_GOING=1` lets the lanes after a failed one
finish, so that one run lists every failure; without it the first failure stops
the rest. In the merge gate, `VELOX_CI_GROUPS` names the groups in
place of `ci-changes.sh`: `VELOX_CI_GROUPS= bash scripts/ci-local.sh` runs the
ORM's checks alone, and `VELOX_CI_GROUPS=otel` adds `otel`'s.

CI tests PostgreSQL 14 and 18. `VELOX_CI_MATRIX=1 bash scripts/ci-local.sh`
runs the tests again on PostgreSQL 14 at the end, in every module the run's
level tests, one module at a time on `velox`. It reads the image from
`.github/workflows/ci.yml`. The root module's tests have a 40-minute timeout on
PostgreSQL 14, and 20 minutes on 18.

`ci.yml` has the same levels. A pull request is the merge gate: its `changes`
job runs `scripts/ci-changes.sh` against the pull request's base, and the
`graphql`, `otel` and `bench` jobs, and the group steps of the `test` job, run
on its outputs. A push to `main` is `--full`: every group runs, the root's
tests measure coverage, and the floors are checked. A weekly scheduled run
is a push's, so that `gqlgen_latest` and govulncheck meet the newest gqlgen
and vulnerability database without a commit, and adds `fuzz-long`, which
runs each fuzz target for 5 minutes. `ci-local.sh` has no `fuzz-long`.

`TestCILocalMirrorsCI` fails when the two scripts stop running the same
commands in the same directories at the same levels. `TestCIGateIsTheORM`
fails when the merge gate loses an ORM check or a contrib test joins it, and
`TestCIChangesGroups` and `TestCIChangesDerivesGroups` check
`ci-changes.sh`'s rules.

The script removes its containers on exit. It does not push.

### Merging, for agents

Agents that work in parallel share the machine, so a check costs every
session. Iterate with `scripts/quick.sh`. Run the merge gate,
`bash scripts/ci-local.sh`, once, at the end, before the merge. Leave
`--full` for the push. Never run two `ci-local.sh` at once: both use the
compose project `velox-ci`.

### The quick loop

`scripts/quick.sh` is for the inner loop, not for a merge or a push. It runs `gofmt`,
`go vet` and `go test -short` in each module that has changed since `main`,
committed or not, on SQLite only, without `-race`, and with go test's cache, so
a package that did not change is not tested again. `-short` skips the tests
that build whole modules, and it runs no linter: a change to a signature that
generated code or an embedded source calls shows only without `-short`, and
`unconvert` and `staticcheck` findings only with `-lint`. Before the merge gate,
run `scripts/quick.sh -lint -long`.

```sh
scripts/quick.sh          # the changed modules
scripts/quick.sh -all     # every module
scripts/quick.sh -race    # with the race detector
scripts/quick.sh -long    # without -short
scripts/quick.sh -lint    # with golangci-lint, as CI runs it
```

The other modules reach the root through a `replace`: after a change to the
root's API, run it with `-all`.

## Database tests

Without a database variable, the PostgreSQL and MySQL tests skip. SQLite always
runs.

| Variable | Meaning |
|---|---|
| `VELOX_TEST_POSTGRES` | The PostgreSQL DSN. It must name a database. |
| `VELOX_TEST_MYSQL` | The MySQL DSN of the test database. |
| `VELOX_TEST_MYSQL_ADMIN` | MySQL's root DSN. The routing and migrate tests use it to make databases beside the test one. |
| `VELOX_ITEST_REQUIRE` | When it is `1`, a test run fails if a database variable it needs is unset, rather than skipping. CI and `ci-local.sh` set it. A test reads a database variable with `internal/dbenv`'s `Need` or `Optional`, or its package's `TestMain` checks them all. |
| `VELOX_DB` | The database DSN that `velox-gen migrate apply`, `status`, `drift`, `baseline` and `resolve` read when `-db` is not given. It is not a test variable. |
| `VELOX_CI_POSTGRES_IMAGE` | The PostgreSQL image of `scripts/docker-compose.ci.yml`. The default is PostgreSQL 18. `VELOX_CI_MATRIX=1` sets it to 14. |

To run the database tests without `ci-local.sh`, start the same databases and
export the DSNs of `scripts/docker-compose.ci.yml`:

```sh
docker compose -f scripts/docker-compose.ci.yml -p velox-ci up -d --wait
export VELOX_TEST_POSTGRES='postgres://velox:velox@127.0.0.1:55432/velox?sslmode=disable'
export VELOX_TEST_MYSQL='velox:velox@tcp(127.0.0.1:53306)/velox?parseTime=true&clientFoundRows=true'
export VELOX_TEST_MYSQL_ADMIN='root:velox@tcp(127.0.0.1:53306)/?parseTime=true&clientFoundRows=true'
export VELOX_ITEST_REQUIRE=1
go test -race -count=1 ./...
docker compose -f scripts/docker-compose.ci.yml -p velox-ci down -v
```

Do not run this while `ci-local.sh` runs: both use the compose project
`velox-ci`.

## Generated code

CI fails when a generated file is stale.

- `handles.go` comes from `go generate .` in the root. Run it, and commit the
  result. `TestHandlesFileIsCurrent` checks it.
- The test models and the examples come from `velox-gen`. After a change to the
  generator or to a schema, regenerate and commit the output:

  ```sh
  go run ./cmd/velox-gen -out internal/testmodel -package testmodel ./internal/testmodel/schema
  go run ./cmd/velox-gen -out internal/testbind -package testbind ./internal/testbind/schema
  cd examples && go tool velox-gen -out ./start/veloxgen ./start/veloxschema
  ```

  Do the last line for each example directory. `examples/graphql` also needs
  `-plugin velox-graphql` and `go -C graphql tool gqlgen generate`. The commands
  CI runs to check them are in `scripts/ci-local.sh`.
- velox-gen writes one package, veloxgen by default: `velox.go` and an
  `<entity>.go` per entity. veloxgen imports the schema package by its own
  name when a descriptor names a schema's value,
  `Schema: veloxschema.Issue{}`, because the schema or a mixin it lists
  declares behaviour, or reads a closure default. `velox/schema` is then
  imported as `schema`, or as `veloxschema` when the schema package is also
  named `schema`. The schema package never imports veloxgen (decisions 0039,
  0040 and 0065). A run removes the generated files it
  no longer writes.
- Golden files are rewritten with the test package's `-update` flag. Run it for
  one package, and read the diff before you commit it:

  ```sh
  go test ./internal/codegen -update
  ```

  The root module's packages with the flag are `internal/codegen`, `internal/ddl`,
  `migrate` and `cmd/velox-gen`. In `contrib/graphql` they are
  `internal/gogen`, `internal/sdl` and `internal/gqlplugin` (its
  `testdata/oldvelox` goldens). Each example's test has it too, for its
  `testdata/output.golden`: run `go test ./start -update` in `examples`.

A change to the generated code's shape replaces `GeneratedCodeIsVersionN` with
`N+1`, in a minor release, with a line in `CHANGELOG.md`.
`internal/codegen/testdata/golden/shape.txt` records the version with a hash
of the golden code, without its comments and blank lines.
`TestGeneratedCodeShape` fails when the hash changes and the version does
not, and `go test ./internal/codegen -update` records a new hash only with a
new version.

## Coverage floors

`scripts/coverage-floors.txt` holds a floor for each package, in percent. A
floor is the coverage measured at its commit minus 1.0. `scripts/covfloor`
checks the merged profiles of the five modules with tests against them, in
`scripts/ci-local.sh --full` and on a push to `main`:

```sh
go run ./scripts/covfloor -floors scripts/coverage-floors.txt cover-root.out cover-root-graphql.out cover-examples.out cover-examples-graphql.out cover-examples-otel.out cover-veloxotel.out cover-graphql.out cover-veloxvet.out
```

The profiles are the `-coverprofile` files of the test runs above. The
examples module writes three: its ORM examples, `examples/graphql` and
`examples/otel`, which run with their groups. A new
package needs a line. After you add tests, raise the floor to the measured
value minus 1.0. The checker prints that value. The file's header has the rest.

## Fuzz targets

There are sixteen. CI runs each for 10 or 20 seconds, and for 5 minutes in
the weekly `fuzz-long` job:

```sh
go test -run XXX -fuzz '^FuzzRender$' -fuzztime 10s ./internal/engine
```

The targets are `FuzzRender`, `FuzzRenderWrite`, `FuzzQuote`, `FuzzScope`,
`FuzzOrderValue` and `FuzzParseTextTime` in `internal/engine`,
`FuzzConstraint` in `internal/dberr`, `FuzzColumnScan` in `internal/conn`,
`FuzzLiteral` in `internal/ddl`, `FuzzSplit` and `FuzzDiff` in `migrate`,
and, run from `contrib/graphql`, `FuzzDecodeCursor` in `veloxgql`,
`FuzzCost` in `veloxgql/internal/cost`, `FuzzMsgpackCursor` in
`veloxgql/internal/gqlcore`, `FuzzWSFrames` in `veloxgql/gqlgenx` and
`FuzzRequestCheck` in `veloxgql/gqlgenx/internal/request`.
`.github/workflows/ci.yml` and `scripts/ci-local.sh` list them with their
packages and times.

There is no committed corpus yet: the targets' seeds are their `f.Add` calls.
A new target needs a line in each of `ci.yml`'s `fuzz` and `fuzz-long`
jobs and one in `ci-local.sh`. Anchor its name
with `^` and `$`. `go test -fuzz` exits 0 when its pattern matches nothing, so
`TestFuzzLinesNameRealTargets` checks each line against its package. A crash writes a file under `testdata/fuzz`. Commit that
file with the fix, so that the fix keeps a test.

## Benchmarks

`scripts/bench-compare.sh` runs the benchmarks of the root, `contrib/veloxotel`
and `examples/graphql`, and compares them with `bench/baseline` using benchstat.
It only reports: the baselines come from one machine, so read allocs/op and B/op
across machines and sec/op only on the same hardware. The budget tests enforce
allocation counts.

`scripts/bench-compare.sh -update` writes the baselines. Run it on an idle
machine, and commit the three files with the reason. `bench/baseline/README.md`
has the provenance.

`bench/scale` measures the build and link cost of a large generated model, and
`scripts/scale-check.sh` compares it with `bench/scale/thresholds.json`:

```sh
scripts/scale-check.sh -n 500 -s 100
scripts/scale-check.sh -n 500 -s 100 -graphql
```

Binary size and link memory differ by platform, so each platform has thresholds
of its own, keyed by GOOS/GOARCH: darwin/arm64, measured on an M3 Max, and
linux/amd64, from CI's runs. Going over one fails. A platform with none, such as
linux/arm64, gets a warning. A failed build fails everywhere. Recalibrate a
platform by the rule in its `_measured` notes; the Linux entries came from the
logs of past CI runs (`gh run view --job <id> --log`).

`go test -run '^$' -bench '^BenchmarkScan$' -benchmem -count 6 ./internal/integration`
(with the database variables set) measures the read path on every database;
`docs/decisions/0018-pgx-stdlib-scan-wrapper.md` has its before and after.

`go test -run '^$' -bench '^BenchmarkTree$' -count 6 ./internal/integration`
(with the database variables set) compares a recursive Via's `With` with a
loop of `LoadEach`, one level a statement, on every database;
`docs/decisions/0196-recursive-via.md` has the figures.

`go test -run '^$' -bench '^BenchmarkCacheHitParallel$' -cpu=1,4,8,16 -count 6 ./internal/engine`
measures render-cache hits from many goroutines: `shared` is one cache, as a
DB has, and `own` is a cache per goroutine, the bound a sharded cache could
reach. If `shared` stops scaling while `own` keeps going, the cache's lock is
the limit.

`go test -run '^$' -bench BenchmarkInsert -count 10 ./internal/apitest`
measures one Insert on SQLite, without and with hooks; ADR 0193 has its
before and after.

`go test -run '^$' -bench BenchmarkCreateSQLite -benchtime 5x ./migrate` and
`go test -run '^$' -bench BenchmarkOpenSQLite -benchtime 20x ./veloxtest`
measure `migrate.Create` and `veloxtest.Open` on SQLite at bench/scale's 500
schemas (`internal/benchschema`); `docs/decisions/0147-sqlite-memory-and-fast-test-databases.md`
has the figures.

`bash bench/compare/run.sh` measures velox, veloxe and ent. It takes hours,
starts PostgreSQL, and writes `bench/compare/results/`. Each run's
`report-tables.md` is its report; the latest run's directory is the
newest under `bench/compare/results/`.
`docs/history/reviews/2026-10-29-perf-comparison.md` is the first, with
the method.

## Docs

- `TestReadmeQuickStart` runs the quick start of `README.md` in a temporary module.
  After a change to its steps, keep each block in order and each Go block's first
  line naming its file.
- Godoc is for the user of the package. It cites no spec, plan, ruling or wave
  (`TestGodocCitesNoSpec`).
- Every exported method has a doc comment (`TestExportedMethodsHaveDocs`).
  Generated-only API is marked as such (`TestGeneratedOnlyAPIIsMarked`).
- Write short declarative sentences, one claim to a sentence. A sentence about
  behaviour has a test, a run or a grep behind it.
- Wrap comments at the file's width, about 78 columns.

## Go style

velox follows the [Google Go style guide](https://google.github.io/styleguide/go/):
its guide, decisions and best practices, which build on Effective Go and Go
Code Review Comments. Most of it is checked: `.golangci.yml` runs staticcheck
with every check but ST1000, and revive with the guide's naming, doc-comment,
error-flow, import and `any` rules. `scripts/revive.toml` mirrors those rules
for generated code (`TestReviveConfigsAgree`).

Tests use the standard library only, with no assertion library:

- A failure prints got and want: `Func(in) = got, want want`, or
  `"...:\n got %s\nwant %s"` for SQL and other long text.
  `TestFailuresPrintWant` fails a message that omits a want… value its
  condition compares with. A golden-file diff names its file and `-update`
  instead.
- Compare slices and maps of comparable values with `slices.Equal` and
  `maps.Equal`, which check types at compile time. They count nil and empty
  as equal; where a test tells them apart, and for other values, use
  `reflect.DeepEqual`.
- A setup or assertion helper calls `t.Helper()` first, so a failure names
  its caller's line. A shared test body, which runs subtests or holds the
  checks themselves, does not: its failure names its own line. velox does not take go-cmp, to keep the root module's
  dependencies to its three drivers.

velox departs from the guide on purpose in two places:

- A constructor or option panics on API misuse, such as `WithFilter(nil)` or
  an unknown dialect passed to `Open`, as `regexp.MustCompile` does. A failure
  that depends on data or the database is an error.
- A veloxgql adapter package registers itself in `init` when linked (decision
  0173), as a `database/sql` driver does.

## Commits

Name the area, then what changed: `migrate: a PostgreSQL unique constraint is
Index.Constraint`. Stage files by name. Run the merge gate before you merge, and
`scripts/ci-local.sh --full` before you push.

## Releases

The root, `veloxvet`, `contrib/graphql` and `contrib/veloxotel` are published
together, at one version. In the tree the contrib modules reach the root through a
`replace`, which Go ignores in a dependency, so each tag must require a real version
of the root. `veloxvet` requires nothing of the root and is tagged with it.
`scripts/release.sh` does that in three steps, and only prints what to push:

```sh
scripts/release.sh root v1.2.3     # then push the two tags
scripts/release.sh contrib v1.2.3  # then push the commit and the two tags
scripts/release.sh dev v1.2.3      # then push the commit
```

Before you tag, check the release on a clean tree. `-base=none` is for the first
tag, which has no earlier release to compare with. After it, `-base` names the last
release, so that the check compares the API:

```sh
go run golang.org/x/exp/cmd/gorelease@latest -base=none -version=v1.0.0
```

Nothing is released yet. The first tag is `v1.0.0`. Never tag `v0.1.0`, `v0.2.0`,
`v0.2.1` or `v0.3.0`: the Go checksum database holds another project's contents for
those versions at this path (`docs/decisions/0023-module-path.md`). `go.mod`
retracts them, so `go get` warns a module that requires one once `v1.0.0`
is published.

For the first release, the repository must first be published as `syssam/velox`,
with private vulnerability reporting turned on. Then remove the "Not released yet"
section of `README.md` and the marked paragraph of `SECURITY.md`.

## License

See the License section of README.md.
