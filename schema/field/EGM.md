# schema/field

## Overview
Typed field builders (bool, numbers, string, text, bytes, time, UUID, JSON,
enum, other) over shared generic option sets. Builders never panic: misuse is
recorded in `desc.Field.Errs`, and `Descriptor()` re-checks the options that
depend on one another. velox-gen reports each error with file and line.

## Interface
- Constructors: `Bool`, `Int`...`Int64`, `Uint`...`Uint64`, `Float`,
  `Float32`, `Number[T]`, `String`, `Text`, `Bytes`, `Time`, `UUID`,
  `UUIDOf[T]`, `JSON`, `Strings`, `Ints`, `Floats`, `Enum`, `EnumOf[T]`,
  `Other` (`[builders.go]`).
- Builders: `BoolBuilder`, `NumberBuilder[T]`, `StringBuilder`,
  `BytesBuilder`, `TimeBuilder`, `UUIDBuilder`, `UUIDOfBuilder[T]`,
  `JSONBuilder`, `EnumBuilder`, `EnumOfBuilder[T]`, `OtherBuilder`
  (`[builders.go]`).
- Common options: `Optional`, `Nillable`, `Immutable`, `Unique`, `Sensitive`,
  `Comment`, `StorageKey`, `SchemaType`, `StructTag`, `Annotations`,
  `Descriptor` (`[field.go:common]`). Typed options: `Default`,
  `DefaultFunc`, `UpdateDefault`, `Validate`, `GoType` (`[field.go:typed]`).
  Only `BoolBuilder`, `NumberBuilder[T]`, `StringBuilder` and `BytesBuilder`
  embed them. `TimeBuilder` has its own `Default`, `UpdateDefault` and
  `GoType`. `EnumBuilder` has `Default(string)` and `GoType(EnumValues)`.
  `UUIDBuilder`, `UUIDOfBuilder[T]`, `JSONBuilder`, `OtherBuilder` and
  `EnumOfBuilder[T]` have only their own `Default`
  (`[builders.go:TimeBuilder]`, `[builders.go:EnumBuilder]`).
- Number: `Version`, `Range`, `Min`, `Max`, `Positive`, `Negative`,
  `NonNegative`. String/bytes: `NotEmpty`, `MinLen`, `MaxLen`,
  `MinRuneLen`, `MaxRuneLen`, `Match`. Enum: `Values`, `NamedValues`
  (`[builders.go]`).
- Constraints: `Numeric`, `EnumValues`, `EnumType` (`[builders.go]`).

## Invariants
- Misuse goes to `Descriptor().Errs`, never a panic: nil validator or regexp,
  nil or wrong-kind `GoType`, a `GoType` that velox-gen cannot write, a nil
  type given to `UUID`, `JSON` or `Other`, odd `NamedValues`, unknown
  `SchemaType` dialect, an empty `Range` and a `Range` given twice
  (`[field.go:fail]`, `[field.go:writable]`, `[builders.go:withType]`,
  `[field.go:contradictions]`).
- `Descriptor()` runs `finish` on every call. `finish` rebuilds `Errs` from
  the options' `OptionErrs` and what it finds, so repeated calls are safe
  (`[field.go:finish]`, `[field.go:failFinish]`).
- `Default` with `DefaultFunc` is an error, and so is `Immutable` with
  `UpdateDefault`. `Version` must be an integer, not named `id`, and not
  Nillable, Immutable or UpdateDefault (`[field.go:finish]`,
  `[field.go:contradictions]`).
- `DefaultFunc`/`UpdateDefault` must be a non-nil `func()` returning a type
  assignable to the field's (`[field.go:checkFunc]`).
- A time field's `Default` and `UpdateDefault` must be a non-nil
  `func() time.Time`, and its `GoType` must convert from `time.Time`
  (`[field.go:checkTimeFunc]`).
- A uuid field's `Default` must be a `func()` returning the field's type, and
  an enum `Default` must be one of its values (`[field.go:finish]`).
- Contradictory bounds are errors: a bound given twice, Min above Max, MaxLen
  with MaxRuneLen (`[field.go:contradictions]`).
- A constant `Default` that fails the field's built-in checks is an error,
  except an Optional field's zero (`[field.go:defaultPasses]`).
- Enforced by velox-gen: an Optional non-Nillable field needs a Default or
  DefaultFunc (JSON excepted; ADR 0063), and a Unique JSON field is refused
  (`[field.go:Optional]`, `[field.go:Unique]` docs).

## Side Effects
- None. `desc.Caller()` reads the stack to record the declaration site
  (`[builders.go:newField]`).

## Verification
- Run: `go test ./schema/...` (from the repo root)
