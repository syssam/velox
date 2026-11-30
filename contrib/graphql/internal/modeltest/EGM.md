# modeltest

## Overview
Test support for the GraphQL packages. It is a non-test file that imports
`testing`, embeds JSON `plugin.Model` fixtures, and returns a fresh copy of
one on every call. Only tests import it.

## Interface
- [modeltest.go:Model] model.json, with `relay_connection` set on every
  entity that has a `query_field`.
- [modeltest.go:EdgeSchema] edgeschema.json (edge schemas), with relay on.
- [modeltest.go:SalesOrder] salesorder.json (an old-velox application),
  unchanged.
- [modeltest.go:Initialisms] initialisms.json (Go names that start with an
  initialism), unchanged.
- [modeltest.go:GraphQLGo] `Model` with `field_name` removed from the field
  and edge annotations.
- [modeltest.go:NoRelay] Removes `relay_connection` from every entity with a
  `query_field`.

## Invariants
- [modeltest.go:Model] Every call decodes the embedded bytes into a new
  `plugin.Model`, so a test may change the result. A decode error calls
  `t.Fatal`.
- [modeltest.go:relay] Only entities whose `graphql` annotation contains
  `query_field` are changed.
- [modeltest.go:unname] Only `field_name` is removed. Other annotation keys
  stay.

## Side Effects
- [modeltest.go:modelJSON] Embeds model.json, edgeschema.json,
  salesorder.json and initialisms.json at compile time with `//go:embed`.
- Calls `t.Helper` and `t.Fatal` on the given `testing.TB`. It has no
  global state.

## Verification
- Run: `cd contrib/graphql && go test ./internal/...`
