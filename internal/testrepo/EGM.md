# internal/testrepo

## Overview
A stand-in application repository layer for `internal/apitest`'s tests of
`velox.WithCallerSkip`. It runs statements on behalf of its callers.

## Interface
- `FirstInvoice(ctx, *velox.DB) error` reads one `testmodel` invoice [testrepo.go:FirstInvoice].

## Invariants
- None.

## Side Effects
- Runs one read query on the given DB [testrepo.go:FirstInvoice].

## Verification
- Run: `go test ./internal/apitest/...`
