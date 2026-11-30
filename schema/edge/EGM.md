# schema/edge

## Overview
Builders for relations: `To` (owning side) and `From` (inverse), with
storage, foreign-key action and edge-schema (`Through`) options. Misuse is
recorded on the descriptor's `Errs`, not panicked.

## Interface
- `[edge.go:To]` `To(name, t any) *AssocBuilder` and `[edge.go:From]`
  `From(name, t any) *InverseBuilder`; `t` is a schema's `Type` method
  expression such as `Post.Type`.
- `[edge.go:AssocBuilder]`: `Unique`, `Required`, `Immutable`, `Field`,
  `StorageKey`, `OnDelete`, `Through`, `Comment`, `Annotations`, `From`,
  `Descriptor`.
- `[edge.go:InverseBuilder]`: `Ref` plus the same options.
- `[edge.go:StorageOption]` constructors `Table`, `Column`, `Columns`,
  `Symbol`, `Symbols`.
- `[edge.go:Action]` with `Cascade`, `SetNull`, `Restrict`, `NoAction`.

## Invariants
- A type argument that is not a schema's `Type` method expression records an
  error and leaves `Type` unset (`[edge.go:typ]`, `[edge.go:newEdge]`).
- An `OnDelete` outside the four actions records an error
  (`[edge.go:setOnDelete]`). `Through` needs a name and a valid type
  (`[edge.go:setThrough]`).
- An inline `To(...).From(name)` puts the inverse in the root edge's `Ref`;
  `Descriptor` returns the root (`[edge.go:AssocBuilder.From]`).
- Enforced by velox-gen: `Table` only on many-to-many edges; `SetNull` needs a
  NULL-able key; both sides of a relation must agree on `OnDelete`
  (`[edge.go:Table]`, `[edge.go:OnDelete]` docs).

## Side Effects
- None. `desc.Caller()` records the declaration site (`[edge.go:To]`).

## Verification
- Run: `go test ./schema/...` (from the repo root)
