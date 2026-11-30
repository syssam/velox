# request

## Overview
Bounds a request's operation name, document and variables by
`veloxgql.Limits` before an engine parses or validates them. The walks are
linear, and the package imports no engine. `gqlgenx.RequestLimit` and
`gqlgenx.CostLimit` call it.

## Interface
- [request.go:Bounds] [request.go:NewBounds] The limits plus the schema's
  longest name and widest input weight.
- [request.go:Check] Checks the name, then the document when the query is
  non-empty, then the variables. An empty query (an APQ hash) has variables
  of unknown type.
- [request.go:CheckDocument] Parses with a token limit and bounds the
  document.
- [request.go:CheckVariables] Bounds the variables' depth, bytes and
  weighted nodes.
- [request.go:TooLarge] A BAD_USER_INPUT error wrapping
  `veloxgql.ErrRequestTooLarge`.
- [request.go:CostLimits] [request.go:CostError] The cost limits, and a
  `CodeTooCostly` error wrapping `veloxgql.ErrTooCostly` or nil.

## Invariants
- [request.go:CheckDocument] A query over `MaxBodyBytes` is refused before
  parsing. `MaxTokens` is enforced by the parser. [request.go:parseFailed]
  A parse error gets the code `GRAPHQL_PARSE_FAILED`.
- [request.go:docWalk] Refuses names over the bound, more than
  `MaxFragments` fragments, more than `MaxFields` fields or spreads, nesting
  over `MaxDepth`, and literals over `MaxLiteralBytes`.
- [request.go:merger] Field-merge work is bounded per field (conflicting and
  agreeing pairs and steps). Fragment cycles end at the depth bound.
- [request.go:varWalk.value] Variables over `MaxDepth`, `MaxVariableNodes`
  or `MaxBodyBytes` are refused. An input object weighs its input weight
  times 4.
- [request.go:CostError] Introspection over `MaxIntrospectionCost` is
  reported first, then cost over `MaxCost`.

## Side Effects
- None.

## Verification
- Run: `cd contrib/graphql && go test ./veloxgql/gqlgenx/...`
- Fuzz: `FuzzRequestCheck` checks that `Check` never panics, refuses only with a
  parse error or `ErrRequestTooLarge` and a message, decides the same each
  time, and passes under twice the limits what it passes under small ones
  [request_fuzz_test.go:FuzzRequestCheck].
