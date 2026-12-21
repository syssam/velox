# internal/codegen/loadjson

## Overview
The load model: versioned JSON that `schema/load`'s `Marshal` writes from
inside velox-gen's temporary program and that `internal/codegen` reads back.
The format is internal and changes with `Version`.

## Interface
- `Version = 11` is the JSON format version [loadjson.go:Version].
- `SchemaPath = "github.com/syssam/velox/schema"` identifies schemas by their embedding of `schema.Schema` [loadjson.go:SchemaPath].
- `Model` (`Version`, `Package`, `Schemas`, `Errors`) [loadjson.go:Model].
- Element types: `Schema`, `Field`, `Edge`, `Index`, `Check`, `Enum`, `GoType`, `FuncRef`, `Mixin`, `OpClass`, `Through`, `Position`, `Error` [loadjson.go:Schema] [loadjson.go:Error].

## Invariants
- `Model.Schemas` is sorted by name, and `Errors` by schema [loadjson.go:Model].
- Writer and reader must agree on `Version`. codegen refuses any other version [loadjson.go:Version] [../load.go:decodeModel].
- `Position` records an element's index in its declaring list and, for a mixed-in element, the mixin's index [loadjson.go:Position].

## Side Effects
- None (data types only).

## Verification
- Run: `go test ./internal/codegen/... ./schema/load/...`
