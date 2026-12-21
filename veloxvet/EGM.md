# veloxvet

## Overview
Module `github.com/syssam/velox/veloxvet` (its own `go.mod`) provides
`go/analysis` analyzers for code that uses velox: `Unbounded`,
`ZeroDefault`, `Handles` and the opt-in `LockTx`. It names velox types by import path
and does not import velox, so the vettool does not build velox
(`[doc.go:package doc]`). `Unbounded` and `LockTx` use `go/ssa` form.
`ZeroDefault` is AST-based and uses SSA lazily, to decide whether a
tracked variable's zero reaches the insert
(`[unbounded.go:buildSSA]`, `[zerodefault.go:zeroChecker.flows]`). All
three require the unexported `[unbounded.go:ssaOnce]` (name `veloxssa`),
whose one build they share when `-locktx.enable` is set; otherwise each
builds its own (`[unbounded.go:sharedSSA]`).
`Handles` is AST-based and builds no SSA.

## Interface
- `[doc.go:Analyzers]` = `{Unbounded, ZeroDefault, Handles, LockTx}`.
- `[unbounded.go:Unbounded]` (name `unbounded`) and fact
  `[unbounded.go:freshQuery]`; waiver `//velox:unbounded-ok`
  (`[unbounded.go:directive]`).
- `[zerodefault.go:ZeroDefault]` (name `zerodefault`), fact
  `[zerodefault.go:defaults]`, which carries `[zerodefault.go:defaultField]`
  structs; waiver `//velox:zero-ok` (`[zerodefault.go:zeroDirective]`).
- `[handles.go:Handles]` (name `handles`), fact `[handles.go:handleVar]`
  on a handle variable, which carries `[handles.go:edgeRule]` structs of
  `[handles.go:refusal]`; waiver `//velox:handle-ok`
  (`[handles.go:handleDirective]`).
- `[locktx.go:LockTx]` (name `locktx`), flag `-locktx.enable`
  (`[locktx.go:init]`), facts `[locktx.go:locksOnParam]`,
  `[locktx.go:txCallback]` and `[locktx.go:queryFrom]`; waiver
  `//velox:lock-ok` (`[locktx.go:lockDirective]`). `locksOnParam` carries
  `[locktx.go:paramLock]` structs, which carry `[locktx.go:lockCond]`.
- Child contract: [`./cmd/EGM.md`](./cmd/EGM.md) - the `veloxvet` command.

## Invariants
- All four analyzers skip a package that does not transitively import
  `github.com/syssam/velox` (`[unbounded.go:reaches]`,
  `[locktx.go:runLockTx]`, `[handles.go:runHandles]`).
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
- The `defaults` fact comes from `velox.Descriptor[E]` literals in the package
  that declares `E` (`[zerodefault.go:exportDefaults]`).
- The `handleVar` fact comes from a package variable whose value is a
  literal of a struct of the package, every field of which is a velox
  handle literal; a `Rel` field's refusals come from the `Descriptor`
  literal of its owner, `I` indexing `Edges` (`[handles.go:handlesOf]`,
  `[handles.go:readDescriptor]`, `[handles.go:readEdge]`). A literal in a
  test file counts only for an entity the package's other files do not
  describe (`[handles.go:descriptors]`).
- Handles reports a setter only for refusals velox's
  `internal/engine/edgeset.go` makes for the edge, or its validation of a
  Required edge's key in `internal/engine/validate.go`, with its error text;
  a condition on the target needs the target's Descriptor in the same
  package, and an unreadable Descriptor or edge gives none
  (`[handles.go:entityDesc.refusals]`, `[handles.go:entityDesc.linkRefusal]`).
  The setter's receiver must be the variable's field, directly or through
  `relKeeps` (`[handles.go:handlesChecker.call]`).
- Handles reports an assignment to a handle variable, or a field of one
  reached without a pointer, only outside the variable's package
  (`[handles.go:handlesChecker.write]`).
- LockTx does nothing unless `-locktx.enable` is set
  (`[locktx.go:runLockTx]`). It reports a locking read (`ForUpdate` or
  `ForShare`, then a read) whose handle is not a transaction's on every path.
  It also reports calls of helpers whose `locksOnParam` fact locks the
  argument given (`[locktx.go:checkCall]`, `[locktx.go:handle.txOnly]`).
- LockTx bounds: 64 query paths, 8 gates per lock, 16 fixpoint rounds
  (`[locktx.go:maxPaths]`, `[locktx.go:maxGates]`,
  `[locktx.go:maxRounds]`).
- A waiver directive counts on any line of the enclosing statement or alone on
  the line before it, and only when the comment is the directive or the
  directive followed by a space (`[directive.go:waives]`,
  `[directive.go:findDirectives]`).

## Side Effects
- Exports object facts (`freshQuery`, `defaults`, `handleVar`, `locksOnParam`,
  `txCallback`, `queryFrom`) and reports diagnostics via `pass.Reportf`; no
  suggested fixes (`[unbounded.go:runUnbounded]`,
  `[zerodefault.go:report]`, `[locktx.go:runLockTx]`).
- `init` registers `-enable` on `LockTx.Flags`, bound to a process-global
  bool (`[locktx.go:init]`).
- Reads source files through `pass.ReadFile` to place directives
  (`[directive.go:findDirectives]`).

## Verification
- Run: `go test ./...` from `veloxvet/` (own module)
