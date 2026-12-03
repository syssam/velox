# internal/codegen

## Overview
velox-gen's core. It loads a user's schema package and turns it into a
`Graph`. `Build` resolves entities, tables, IDs, relations and foreign keys,
and checks the numbered schema rules. It checks schema behaviour (Policy,
Hooks, Interceptors) with `go/types`. `Lower` maps the Graph to `Out`, the Go
names, types, handles, enums and join entities, and `Render` writes
gofmt-formatted files. It also builds the migration model (`Tables`) and the
plugin model (`PluginModel`). Callers: `internal/genrun`, `cmd/velox-gen`,
`migrate`, `schema/load`, `veloxtest`, `bench/scale`.

The fixture packages `internal/errors`, `internal/other` and `internal/sch`
(one tiny type each) exist only for this package's tests. They are covered
here instead of in their own contracts.

## Interface
- Pipeline: `Cache.Inspect` lists schema candidates, `Load` returns a `*loadjson.Model`, `Build(m)` returns a `*Graph`, `Lower(g, Config)` returns an `*Out`, and `Render(o)` returns `[]File`. `Generate` is `Lower` then `Render` [load.go:Load] [build.go:Build] [lower.go:Lower] [render.go:Render].
- Graph model: `Graph`, `Entity`, `Field`, `Edge`, `Rel`, `Index`, with `Graph.Entity`, `Entity.Field` and `Entity.Edge` lookups [graph.go:Graph].
- Output model: `Out`, `OutEntity`, `OutField`, `OutRel`, `OutIndex`, `OutEnum`, `OutCheck`, `File`, `Config`, `FuncPkg` [out.go:Out] [out.go:Config] [render.go:File] [funcs.go:FuncPkg].
- Behaviour: `SchemaMethods` and `Behaviour` return `map[string]Bound`. `MixinBehaviour` returns `[]MixinBound` per entity. `CheckBehaviour` returns warnings and refusals. `CheckGenImports` refuses a schema that imports gen [behaviour.go:SchemaMethods] [behaviour.go:Behaviour] [mixins.go:MixinBehaviour] [linked.go:CheckBehaviour].
- User files: `CheckUserFiles`, `HasPackageDoc`, `GoFileSystems` with `Systems` (`EverySystem`/`NoSystem`/`SomeSystems`), `ModuleGoVersion` [methods.go:CheckUserFiles] [methods.go:HasPackageDoc] [systems.go:GoFileSystems].
- Other outputs: `Tables(g, dialect)` returns a `*migrate.Schema` or the dialect's refusals (Invariants). `PluginModel(g, o)` returns a `*plugin.Model`. `Describe(w, g, asJSON)` [tables.go:Tables] [plugin.go:PluginModel] [describe.go:Describe].
- Warnings: `EdgeSchemaWarnings`, `SoftDeleteWarnings` [edgeschema_check.go:EdgeSchemaWarnings] [softdelete_check.go:SoftDeleteWarnings].
- `FuncPackages` lists the packages of default and validator funcs [funcs.go:FuncPackages].
- Errors: `Error` (`Pos`, `Schema`, `Where`, `Reason`), `FileError` (`Path`, `Line`, `Reason`), `NoSchemas` [graph.go:Error] [methods.go:FileError] [discover.go:NoSchemas].
- `Cache`, `NewCache`: one run's memo of `go list`/`go env` output and parsed user files [cache.go:Cache]. The passes are Cache methods: `Inspect`, `Behaviour`, `CheckGenImports`, `MixinBehaviour`, `CheckBehaviour` and `FuncPackages` take a `ctx` that stops their go commands; `SchemaMethods`, `CheckUserFiles` and `HasPackageDoc` read files only. The caller passes the Cache explicitly. `Cache.ModuleDir(dir, pattern, env)` answers from a held, successful `go list` and reports ok=false when it holds none; `internal/genrun.ModuleDir` relies on it [cache.go:ModuleDir].
- `TempPrefix` (`.velox-gen-`) starts the name of `Load`'s temp directory; `SweepStaleDirs(modDir, prefix, now)` removes the directories of `modDir` with that prefix last modified more than `StaleAfter` (one hour) before `now`, and `velox-gen verify` uses it for its own directories [load.go:TempPrefix] [load.go:StaleAfter] [load.go:SweepStaleDirs].
- `GeneratedCodeVersion = 33` is the N of `velox.GeneratedCodeIsVersionN` [out.go:GeneratedCodeVersion].

## Invariants
- `Build` returns every broken rule as `*Error` values joined with `errors.Join`, ordered by schema then rule number. It does not change its input [build.go:Build].
- Rule numbers come from the `rules` table and are never reused; `TestRuleTable` checks every `b.fail` number against it [rules.go:rules].
- `Lower` and `Render` are deterministic. Equal inputs give equal results, and Render's file order is entities, then `velox.go`, then `privacy/privacy.go` [lower.go:Lower] [render.go:Render].
- A change to generated code's shape must bump `GeneratedCodeVersion`. `testdata/golden/shape.txt` pins a hash of the shape [out.go:GeneratedCodeVersion].
- The schema package must not import the generated package, directly or through others. A direct import is a `*FileError` at its line; an indirect one names the chain [behaviour.go:Behaviour].
- Behaviour methods take nothing and return `velox.Policy`, `[]velox.Hook` or `[]velox.Interceptor`. A Policy method may also return `<privacy>.Policy` of velox's privacy package. A Policy method whose file imports that package sets `Bound.Privacy`, then `Out.Privacy`, and Render writes `privacy/privacy.go`. Methods are not generic. The older typed shape is refused [behaviour.go:behaviourSignature] [out.go:Bound] [out.go:Out] [behaviour.go:SchemaMethods] [mixins.go:MixinBehaviour].
- `MixinBehaviour` refuses a mixin with behaviour that one entity lists twice (`*Error`) and a behaviour method on a mixin that is itself a generic type (`*FileError`) [mixins.go:MixinBehaviour].
- `Build` renames each declared index whose name does not start with `<table>_` to `<table>_<name>` and marks it `Derived`, so dialects cap it with `ddl.Symbol` (decision 0083) [build.go:prefixIndexNames]. `onDeletes` gives a relation that is not many-to-many and has no action SET NULL when its key is nullable, and no action (NO ACTION) when it is NOT NULL [build.go:onDeletes].
- `Lower` returns `*Error` values joined and ordered by schema for reserved Go names (`Edges`, `QueryX`), names declared twice, label clashes, join tables that are entity tables, unexported GoTypes and import-name clashes. It returns a `*FileError` when the join entity of a bidirectional edge has a Policy with Read, Write, Query or Mutation [lower.go:Lower] [lower.go:bidiPolicyError].
- `Tables` refuses what a dialect cannot hold, as `*Error` values joined and ordered by schema, then element, then index: an unknown dialect, MySQL rows over 65535 bytes, MySQL keys over 3072 bytes or over prefix-indexed columns, decimal defaults that would round, NUL bytes, and PostgreSQL and MySQL column limits [tables.go:Tables] [tables_check.go:checkRow] [tables_check.go:checkKey] [tables_check.go:checkColumn] [tables_check.go:checkDecimalDefault].
- `CheckBehaviour` first enforces rule 70: an edge schema's own or mixin Read/Query policy, interceptor or soft delete is refused. Rule 70 does not go through `b.fail` [linked.go:CheckBehaviour] [edgeschema_check.go:edgeSchemaBehaviour] [rules.go:rules].
- `CheckBehaviour` type-checks constant column, relation and entity names and value kinds given to `velox.FieldEQ`…, `HasEdge`, `HasEdgeWith`, `FieldInSelect` and the Mutation and Row methods. A non-constant name is a warning, checked at run time [linked.go:CheckBehaviour].
- User files in the generated directory may not declare entity-named types or Hooks/Interceptors/Policy methods. A file only some builds include is a `*FileError` [methods.go:CheckUserFiles].
- `Field.MarshalJSON` and `json:"-"` tags keep checkout paths (`Pos`) out of the JSON and the generated output. `Field.MarshalJSON` also clears `DefaultRef`, `UpdateDefaultRef` and `ValidatorRefs`, the loader's function names, so the plugin model does not carry them [graph.go:Field.MarshalJSON].
- The loader's model version must equal `loadjson.Version`, else load fails with "update velox-gen and the velox module together" [load.go:decodeModel].
- A `Cache` serves one run and is safe for concurrent use. It memoises only `go list` and `go env`, and not a command whose context was cancelled [cache.go:run].

## Side Effects
- Runs the `go` command (`list`, `env`, `run`) in the user's module, with the caller's env or `os.Environ()` [cache.go:run].
- `Load` first sweeps `.velox-gen-*` directories of the module that are over an hour old (a SIGKILLed run left them), then writes a temporary `.velox-gen-*` directory with a `main.go` inside the user's module, `go run`s it, and removes the directory. A younger directory may be a concurrent run's and is left alone. The sweep removes what it can and reports nothing [load.go:Cache.Load] [load.go:SweepStaleDirs].
- `Load` installs no signal handler. Its `ctx` stops `go run` (with a one-second `WaitDelay` for the program's pipes), and a deferred call deletes the temp directory; velox-gen cancels that `ctx` on SIGINT/SIGTERM [load.go:Cache.Load, cache.go:runContext].
- Reads and parses user `.go` files and type-checks packages from source against `go list` export data [cache.go:Cache] [linked.go:CheckBehaviour].
- Writes no output files itself: `Render` returns bytes [render.go:Render].

## Subdirectories
- [loadjson](./loadjson/EGM.md): the versioned JSON model passed between `schema/load` and velox-gen.

## Verification
- Run: `go test ./internal/codegen/...` (goldens: `go test ./internal/codegen -update`, then read the diff)
