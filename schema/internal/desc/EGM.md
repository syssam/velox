# schema/internal/desc

## Overview
Plain descriptor data (`Field`, `Edge`, `Index`, `Check`, `Enum`, `GoType`,
`Through`, `Annotation`) filled by the `schema/field`, `schema/edge` and
`schema/index` builders and read by `schema/load`. It also has helpers to
record call sites and describe Go types. Standard library only.

## Interface
- `[desc.go:Field]`, `[desc.go:Edge]`, `[desc.go:Through]`,
  `[desc.go:Index]`, `[desc.go:Check]`, `[desc.go:Enum]`,
  `[desc.go:GoType]`, `[desc.go:Annotation]`.
- `[desc.go:Caller]`, `[desc.go:PosOf]`, `[desc.go:FuncOf]`.
- `[desc.go:GoTypeOf]`, `[desc.go:Unwritable]`.

## Invariants
- `Caller` records only a PC; file and line are looked up later by `PosOf`
  (`[desc.go:Caller]`).
- `GoTypeOf` spells `interface {}` as `any`, sorts and dedupes imports, and
  sets `Marshaler` when `t` or `*t` implements `json.Marshaler` or
  `encoding.TextMarshaler` (`[desc.go:GoTypeOf]`, `[desc.go:spellAny]`).
- `Unwritable` refuses generic instances, unnamed funcs, unnamed interfaces
  with methods, and unnamed structs with unexported fields
  (`[desc.go:Unwritable]`).
- `Errs` hold builder misuse as reasons without the element name
  (`[desc.go:Field]`, `[desc.go:Edge]`).

## Side Effects
- None.

## Verification
- Run: `go test ./schema/...` (from the repo root)
