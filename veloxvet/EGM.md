# veloxvet

## Overview
Module `github.com/syssam/velox/veloxvet` (its own `go.mod`) provides
`go/analysis` analyzers for code that uses velox: `Unbounded`,
`ZeroDefault` and the opt-in `LockTx`. It names velox types by import path
and does not import velox, so the vettool does not build velox
(`[doc.go:package doc]`). `Unbounded` and `LockTx` build `go/ssa` form
themselves. `ZeroDefault` is AST-based and builds SSA lazily, to decide
whether a tracked variable's zero reaches the insert
(`[unbounded.go:buildSSA]`, `[zerodefault.go:zeroChecker.flows]`).

## Interface
- `[doc.go:Analyzers]` = `{Unbounded, ZeroDefault, LockTx}`.
- `[unbounded.go:Unbounded]` (name `unbounded`) and fact
  `[unbounded.go:FreshQuery]`; waiver `//velox:unbounded-ok`
  (`[unbounded.go:directive]`).
- `[zerodefault.go:ZeroDefault]` (name `zerodefault`), fact
  `[zerodefault.go:Defaults]`, which carries `[zerodefault.go:DefaultField]`
  structs; waiver `//velox:zero-ok` (`[zerodefault.go:zeroDirective]`).
- `[locktx.go:LockTx]` (name `locktx`), flag `-locktx.enable`
  (`[locktx.go:init]`), facts `[locktx.go:LocksOnParam]`,
  `[locktx.go:TxCallback]` and `[locktx.go:QueryFrom]`; waiver
  `//velox:lock-ok` (`[locktx.go:lockDirective]`). `LocksOnParam` carries
  `[locktx.go:ParamLock]` structs, which carry `[locktx.go:LockCond]`.
- Child contract: [`./cmd/EGM.md`](./cmd/EGM.md) - the `veloxvet` command.

## Invariants
- All three analyzers skip a package that does not transitively import
  `github.com/syssam/velox` (`[unbounded.go:reaches]`,
  `[locktx.go:runLockTx]`).
- Unbounded reports a read (`All`, `Iter`, `Values`, `IDs`, `Rows`, `SQL`,
  `velox.Scan`, and `TableQuery` reads) only when its query is fresh (no
  `Limit` and no `AllowUnbounded`) on every path; values from parameters,
  fields or unseen calls are unknown and not reported
  (`[unbounded.go:roles]`, `[unbounded.go:get]`).
- Grouped aggregates (`CountBy`, `SumBy`, ...) need `AllowUnbounded`; a
  `Limit` does not satisfy them, and a constant `Limit` <= 0 bounds nothing
  (`[unbounded.go:check]`, `[unbounded.go:nonPositive]`).
- ZeroDefault reports a constant zero given to a field with a schema default
  in a plain `Insert`/`InsertAll` literal or tracked local variable; chains
  with `Set`/`SetInput`, or queries that escape, are not checked
  (`[zerodefault.go:insertName]`, `[zerodefault.go:zeros]`,
  `[zerodefault.go:variable]`).
- An insert is plain when its chain is only `OnConflict`, `Update`,
  `UpdateAll`, `UpdateSet`, `UpdateWhere`, `OnConflictWhere`, `OnConstraint`
  or `DoNothing`, then `Exec` or `SQL`. An insert that is a row of an
  `InsertBulk` is plain too (`[zerodefault.go:zeroChecker.plain]`).
- The `Defaults` fact comes from `velox.Descriptor[E]` literals in the package
  that declares `E` (`[zerodefault.go:exportDefaults]`).
- LockTx does nothing unless `-locktx.enable` is set
  (`[locktx.go:runLockTx]`). It reports a locking read (`ForUpdate` or
  `ForShare`, then a read) whose handle is not a transaction's on every path.
  It also reports calls of helpers whose `LocksOnParam` fact locks the
  argument given (`[locktx.go:checkCall]`, `[locktx.go:handle.txOnly]`).
- LockTx bounds: 64 query paths, 8 gates per lock, 16 fixpoint rounds
  (`[locktx.go:maxPaths]`, `[locktx.go:maxGates]`,
  `[locktx.go:maxRounds]`).
- A waiver directive counts on any line of the enclosing statement or alone on
  the line before it, and only when the comment is the directive or the
  directive followed by a space (`[directive.go:waives]`,
  `[directive.go:findDirectives]`).

## Side Effects
- Exports object facts (`FreshQuery`, `Defaults`, `LocksOnParam`,
  `TxCallback`, `QueryFrom`) and reports diagnostics via `pass.Reportf`; no
  suggested fixes (`[unbounded.go:runUnbounded]`,
  `[zerodefault.go:report]`, `[locktx.go:runLockTx]`).
- `init` registers `-enable` on `LockTx.Flags`, bound to a process-global
  bool (`[locktx.go:init]`).
- Reads source files through `pass.ReadFile` to place directives
  (`[directive.go:findDirectives]`).

## Verification
- Run: `go test ./...` from `veloxvet/` (own module)
