# internal/handlegen

## Overview
Generates the root package's `handles.go`: the column handle types and their
methods. The command [`internal/cmd/handlegen`](../cmd/handlegen/EGM.md) runs
it through `go generate .` in the module root.

## Interface
- `Generate() ([]byte, error)` returns the gofmt-formatted source of `handles.go` [handlegen.go:Generate]. It emits twelve handle kinds: `Col`, `TimeCol`, `OtherCol`, `NumberCol`, `StringCol`, their `Null*` forms, `JSONCol` and `NullJSONCol`, each with its own method set [handlegen.go:kinds].

## Invariants
- The committed `handles.go` must equal `Generate()`'s output. `internal/repocheck`'s `TestHandlesFileIsCurrent` fails otherwise [internal/repocheck/handles_test.go:TestHandlesFileIsCurrent].
- A kind that `Query.Values` and the grouped aggregates read has a blank field `_ *V` (`_ **V` when nullable) from which they infer V. `JSONCol` and `NullJSONCol` have none [handlegen.go:Generate].
- Every method but the unexported `column` has a type parameter `[_ Lazy[V]]` [handlegen.go:Generate].
- `StringCol` has exactly the methods of a text column, each but `column` with a doc comment, and a blank `_` and `I`. `JSONCol` has no `EQ`, `NEQ`, `GT`, `In`, `Asc`, `Desc` or `Like`, has `Set`, `Append`, `Text`, `HasKey`, `Contains` and `Len`, and has the field `I` alone [handlegen_test.go:TestStringColMethods] [handlegen_test.go:TestJSONColHasNoComparisons].
- Handle methods build `Pred[E]` from `engine.Node` ops. `In` with no values is false, and `NotIn` with none is true [handlegen.go:base].

## Side Effects
- None (returns bytes).

## Verification
- Run: `go test ./internal/handlegen` for the method-set tests, and `go test ./internal/repocheck -run '^TestHandle'` (after `go generate .` in the repo root)
