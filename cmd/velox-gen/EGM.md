# velox-gen

## Overview
`velox-gen` is velox's CLI (package main). It generates the typed entity
package from a schema package (`generate`, `verify`, `describe`, `version`)
and manages SQL migration directories (`migrate diff|apply|status|drift|
baseline|resolve|rebase|lint|hash|sql`). It dispatches to `generate.Run`,
`internal/genrun`, `internal/codegen` and the `migrate` package, with fixed
exit codes and signal-held, all-or-nothing writes.

## Interface
- Commands: `generate` (the default when the first argument is not a bare
  word), `verify`, `describe`, `version`, `migrate <sub>`
  (`[main.go:run]`, `[migrate.go:runMigrate]`).
- generate/verify flags: `-out` (default `./veloxgen`), `-package`, `-files`,
  repeatable `-plugin tool[:k=v,...]`; generate also takes `-check`. One
  optional package argument, default `./veloxschema`
  (`[main.go:runGenCommand]`, `[plugin.go:pluginFlag.Set]`).
- Exit codes: 0 ok, 1 error, 2 misuse, 3 stale (generate `-check`, verify,
  `migrate diff`/`hash -check`, status pending, drift change), 130 interrupted
  while writing (`[main.go:interruptedCode]`, `[main.go:printUsage]`).
- `generate` calls `generate.Run`; on `ErrStale` it prints the rerun command
  and returns 3 (`[generate.go:runGenerate]`).
- `verify` builds and runs a temporary program that calls
  `velox.CheckEntity` and `velox.CheckRelation` per entity and relation
  (`[generate.go:runGenerateVerify]`, `[verify.go:checkProgram]`).
- `describe [-json]`: `codegen.Load`, `codegen.Build`, `codegen.Describe`
  (`[describe.go:runDescribe]`).
- `migrate diff` (`-dialect`, `-name`, `-allow`, `-rename-table`,
  `-rename-column`, `-lock-timeout`, `-check`, `-dry-run`, `-db`,
  `-scratch-db`, `-replay`, `-foreign-keys`) plans the schema against the
  directory snapshot with `migrate.NewPlan` (`[migrate_diff.go:runMigrateDiff]`).
- `migrate apply` (`-db`, `-to`, `-resume`, `-lock-wait` default 5m,
  `-dry-run`, `-baseline`) calls `migrate.Up`
  (`[migrate_apply.go:runMigrateApply]`); `status`, `drift`, `resolve`
  call `migrate.Status`, `migrate.Drift`, `migrate.Resolve`
  (`[migrate_apply.go]`).
- `migrate status` and `migrate drift` take `-json`; `drift` also takes
  `-scratch-db`, an empty database that the files up to the last applied
  version are applied to when files are pending
  (`[migrate_apply.go:runMigrateStatus]`, `[migrate_apply.go:runMigrateDrift]`).
- `migrate resolve -version n` takes one action: `-applied`, `-undone`,
  `-statements k`, `-adopt` or `-forget`. `-force reason` and `-scratch-db
  dsn` go with `-applied` and `-adopt` (`[migrate_apply.go:runMigrateResolve]`).
- `migrate baseline -dialect` builds a directory from a live DB with
  `migrate.Baseline` (`[migrate_baseline.go:runMigrateBaseline]`).
- `migrate rebase [-scratch-db] [-replay=false] file.sql... [package]` moves
  the named migration files after the directory's others
  (`[migrate_rebase.go:runMigrateRebase]`); `-replay` (default true) applies
  the files to a scratch database before writing.
- `migrate lint [-since]`, `hash [-check]`, and `sql -dialect` (DDL on
  stdout, for Atlas) (`[migrate.go:runMigrateLint]`,
  `[migrate.go:runMigrateHash]`, `[migrate_sql.go:runMigrateSQL]`).
- `-dir` defaults to `./migrations` (`[migrate.go:defaultMigrations]`); the
  DSN is `-db` or `$VELOX_DB` (`[migrate_db.go:lookupEnv]`).

## Invariants
- Commands that take a package accept only one; more is exit 2
  (`[main.go:tooMany]`).
- `verify` needs `-out` to exist, and exits 3 if a plugin's Go file on disk
  differs from what the plugin would write now
  (`[generate.go:runGenerateVerify]`).
- `-plugin` needs a tool name and unique, non-empty `key=value` options
  (`[plugin.go:pluginFlag.Set]`).
- `migrate sql` needs `-dialect`, refuses a package with no schemas, and fails
  unless the plan is one plain main script (`[migrate_sql.go:runMigrateSQL]`,
  `[migrate_sql.go:plainDirectives]`).
- `migrate diff` refuses a `-dialect` or `-foreign-keys` that disagrees with
  `velox.json`. It refuses to write when the DB history has a version above the
  directory's last file. Destructive changes are blocked unless `-allow`ed
  (`[migrate_diff.go:diffDir]`, `[migrate_diff.go:versionsFree]`).
- `apply -baseline` cannot combine with `-resume` or `-dry-run`, and refuses
  a `-to` below `-baseline` (`[migrate_apply.go:applyRun.misuse]`).
- `resolve` needs `-version` and exactly one action, and `-force` needs a
  reason. `-force` and `-scratch-db` go only with `-applied` or `-adopt`;
  otherwise exit 2 (`[migrate_apply.go:runMigrateResolve]`).
- `drift` refuses a dirty DB or one ahead of the directory. With files
  pending and a version applied, on PostgreSQL or MySQL, it needs
  `-scratch-db` and exits 1 without it (`[migrate_apply.go:runMigrateDrift]`, `[migrate_apply.go:dbCmd.driftWant]`).
  `diff -check` and `rebase` replay through `replayed`, which exits 2 without
  `-scratch-db` on those dialects (`[migrate_diff.go:migrateCmd.replayed]`).
- `baseline` refuses a target that is already a migration directory
  (`[migrate_baseline.go:runMigrateBaseline]`).
- A DSN of the wrong form is exit 2, and a SQLite in-memory DSN is refused
  (`[migrate_db.go:dsnForm]`). Every error and note is passed through
  password and DSN redaction (`[migrate_db.go:secret.redact]`).
- A migration command that reads the directory (`apply`, `status`, `drift`,
  `resolve`, `rebase`, `lint`, `hash`) refuses a `-dir` that does not exist
  (`[migrate.go:migrateCmd.exists]`, `[migrate.go:migrateCmd.readDir]`).
  `migrate diff` starts a new directory when `-dialect` is given and exits 2
  without it; `baseline` creates the directory
  (`[migrate_diff.go:migrateCmd.diffDir]`,
  `[migrate_baseline.go:runMigrateBaseline]`).

## Side Effects
- Writes, rewrites and removes generated files through `generate.Run`, which
  runs plugins as `go tool <name>` (`[generate.go:runGenerate]`).
- `verify` writes a `.velox-verify-*` temp directory in the module, runs
  `go build` and the program, and sweeps such directories older than an hour
  (`[verify.go:runProgram]`, `[verify.go:sweepVerifyDirs]`). The sweep is
  `codegen.SweepStaleDirs` with the `.velox-verify-` prefix.
- Loading a schema compiles the user's module (`codegen.Load`,
  `genrun.LoadModel`) (`[describe.go:runDescribe]`).
- Migration directories are written under held SIGINT/SIGTERM, and partly
  made directories are undone on failure (`[migrate.go:writeDirHeld]`,
  `[migrate.go:undoDirs]`).
- Opens DB connections (pgx, mysql, modernc sqlite) for apply, status, drift,
  resolve, baseline and diff `-db`; apply and resolve write the migration
  history and hold the migration lock (`[migrate_db.go:openDB]`,
  `[migrate_apply.go:runMigrateApply]`).
- Creates scratch SQLite files in temp directories for replay and dry runs
  (`[migrate_diff.go:replayed]`, `[migrate_apply.go:emptyDryRun]`).
- Installs SIGINT/SIGTERM handlers (`[migrate_db.go:notifyContext]`).

## Verification
- Run: `go test ./cmd/velox-gen/...` (from the repo root)
