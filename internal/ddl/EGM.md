# internal/ddl

## Overview
What the generator (`internal/codegen`) and the migration planner (`migrate`)
must agree on byte for byte. It covers database-name caps, migration helper
names, canonical column-type spellings, and enum spellings.

## Interface
- Names: `MaxName = 63` [name.go:MaxName]. `capName` caps velox-made names (not-null checks, migration helpers). `Symbol` caps index and foreign-key names. `PostgresName` mirrors PostgreSQL's `makeObjectName`. `Clip` truncates at a UTF-8 boundary [name.go:capName] [name.go:Symbol] [name.go:PostgresName] [name.go:Clip].
- Helper names: `NotNull`, `Rebuild`, `OldEnum`, `NewIndex`, `OldSequence` [name.go:NotNull] [name.go:Rebuild].
- Quoting: `Literal`, `Unquote`, `Ident` [literal.go:Literal] [literal.go:Ident].
- Types: `NormalizeType(d, t)` gives the form the server prints. `StringType` reports built-in string types [types.go:NormalizeType] [types.go:StringType].
- Enums: `EnumType`, `EnumCheck`, `ParseEnumCheck`, `MySQLEnum`, `ParseMySQLEnum`, `ParseMySQLSet` [enum.go:EnumCheck] [enum.go:ParseMySQLEnum].

## Invariants
- `capName` keeps names of at most 63 bytes. A longer name becomes its first 54 bytes (UTF-8 safe), "_" and 8 hex digits of FNV-1a 32 [name.go:capName].
- `Symbol` uses a limit of 63 on PostgreSQL and 64 on MySQL/SQLite. Over the limit, it uses `name[:limit-33]`, "_" and a 32-hex FNV-1 128 hash, so names from the predecessor stay stable (ADR 0083) [name.go:Symbol].
- `ParseEnumCheck` and `ParseMySQLEnum` invert their writers (`EnumCheck`, `MySQLEnum`). `ParseMySQLSet` has no writer: nothing in the package writes `set('a','b')`, and it only reads MySQL SET types. Space around literals is ignored [enum.go:ParseEnumCheck] [enum.go:ParseMySQLSet].

## Side Effects
- None.

## Verification
- Run: `go test ./internal/ddl/...` (goldens update with `-update`)
