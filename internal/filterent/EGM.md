# internal/filterent

## Overview
The entity a `velox.Filter` is called for. The root aliases it as
`velox.FilterEntity` (ADR 0020), and `veloxtest` builds stand-ins from it.
It lives outside `internal/engine` by ADR 0151.

## Interface
- `Entity` [filterent.go:Entity]. `New(*engine.EntityInfo)` builds one from metadata [filterent.go:New]. `StandIn(name, columns...)` builds a test stand-in [filterent.go:StandIn].
- `Entity.Name()` returns the schema name. `Entity.HasColumn(col)` reports a column [filterent.go:Entity.Name] [filterent.go:Entity.HasColumn].

## Invariants
- Reads only the entity's own metadata: no globals, no lock [filterent.go:Entity].
- The zero `Entity` names nothing and has no column [filterent.go:Entity].

## Side Effects
- None.

## Verification
- Run: `go test ./internal/filterent/...`
