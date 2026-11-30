# privacy

## Overview
Package `privacy` gives a schema ent's privacy-rule vocabulary, so a
`Policy()` written as ent's compiles and decides as ent's does. Its types are
aliases of root `velox` and `internal/engine` names; rule lists sit in
`velox.Policy`'s `Query` and `Mutation` fields beside `Read`, `Write` and
`Insert`.

## Interface
- Decisions: `[privacy.go:Decision]`, `[privacy.go:Allow]`,
  `[privacy.go:Deny]`, `[privacy.go:Skip]`, `[privacy.go:IsDecision]`,
  `[privacy.go:Allowf]`, `[privacy.go:Denyf]`, `[privacy.go:Skipf]`.
- Aliases: `[privacy.go:Policy]` (= `velox.Policy`), `Query`, `Mutation`,
  `Filter`, `QueryRule`, `QueryPolicy`, `MutationRule`, `MutationPolicy`.
- Interfaces: `[privacy.go:QueryMutationRule]`, `[privacy.go:Filterable]`.
- Adapters: `[privacy.go:QueryRuleFunc]`, `[privacy.go:MutationRuleFunc]`,
  `[privacy.go:FilterFunc]`.
- Rules: `[privacy.go:OnMutationOperation]`,
  `[privacy.go:DenyMutationOperationRule]`, `[privacy.go:AlwaysAllowRule]`,
  `[privacy.go:AlwaysDenyRule]`, `[privacy.go:ContextQueryMutationRule]`.
- Context: `[privacy.go:DecisionContext]`, `[privacy.go:DecisionFromContext]`.

## Invariants
- A list runs rules in order: `Skip` or nil continues, `Allow` ends it, `Deny`
  or any other error denies with a `*velox.PolicyError`; a list that runs out
  allows (fail open, unlike `Read`/`Write`/`Insert`) (`[privacy.go:package doc]`).
- `Filter.Where` conditions given before the list ends stay ANDed into the
  statement even after `Allow` (`[privacy.go:package doc]`).
- `Query` rules apply only to statements that only read; `Mutation` rules judge
  inserted rows and narrow UPDATE, DELETE and Save (`[privacy.go:package doc]`).
- `OnMutationOperation` returns `Skip` for any other operation
  (`[privacy.go:OnMutationOperation]`).
- `DecisionContext` with nil or `Skip` returns the parent context, and does not
  lift `Read`, `Write`, `Insert` or interceptors (`[privacy.go:DecisionContext]`,
  package doc).

## Side Effects
- None beyond the returned contexts and errors.

## Verification
- Run: `go test ./privacy/...` (from the repo root)
