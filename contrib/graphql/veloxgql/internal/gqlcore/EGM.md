# gqlcore

## Overview
What [`veloxgql`](../../EGM.md) and [`gqlgraph`](../../gqlgraph/EGM.md)
both need and cannot import from each other: the per-operation batch table,
coded errors and their walk, the msgpack cursor decoder, conversions
between Go values and cursor JSON values, the registry of adapter readers,
and the where-names context slot. It is not part of the API.

## Interface
- [batch.go:Table] [batch.go:NewTable] [batch.go:Add] [batch.go:Find]
  [batch.go:Group] [batch.go:Group.Batch] [batch.go:Batch]
  [batch.go:Batch.Rows] [batch.go:Batch.Counts] [batch.go:Table.Selected]
  Row groups and the read-once edge loads over them.
- [error.go:Error] [error.go:InputErrorf] [error.go:NotFoundf]
  [error.go:Within] [error.go:Coding] [error.go:Coded]
  [error.go:CodeBadUserInput] [error.go:CodeNotFound] Coded errors.
- [errwalk.go:Walk] [errwalk.go:Is] [errwalk.go:As]
  [errwalk.go:NilPointer] An error walk that skips typed-nil pointers.
- [msgpack.go:DecodeMsgpackCursor] [msgpack.go:MsgpackCursor] entgql's
  cursor format.
- [value.go:JSONValue] [value.go:SetValue] [value.go:ErrUnsupported]
  [value.go:ErrMismatch] [value.go:FormatUUID] [value.go:ParseUUID]
  [value.go:TypeName] Cursor value conversions.
- [source.go:Register] [source.go:Reader] [source.go:FieldOf]
  [source.go:SourceOf] [source.go:Selected] [source.go:Field]
  [source.go:Selection] [source.go:SelectionSource] The adapter hook.
- [wherenames.go:AskWhereNames] [wherenames.go:TellWhereNames]
  [wherenames.go:WhereNames] The where-names slot.

## Invariants
- [batch.go:Add] Does nothing outside a field or without a table. A row
  moves to its newest group. [batch.go:Group.Batch] A caller whose
  arguments differ from the first caller's gets nil and reads alone.
- [batch.go:load.get] Each load runs once. If it panics, the other waiters
  get `errPanicked`. [batch.go:load.release] The reader unparks every
  waiter before it returns, so before any is woken; a waiter's own unpark
  is then a no-op.
- [error.go:Error.Error] The text starts with "veloxgql: ".
  [error.go:Within] Keeps a code only when the error itself is coded.
- [msgpack.go:DecodeMsgpackCursor] Strict: canonical base64, bounded
  lengths, scalar arrays only, and the timestamp and binary-time extensions
  only.
- [value.go:SetValue] Integers are range-checked. Times use RFC 3339 with
  nanoseconds. UUIDs use the hyphenated form.
- [source.go:Register] Panics on a nil reader.
  [source.go:Selected] Reports false when the selection cannot be read, so
  the caller reads every column.

## Side Effects
- [source.go:registered] A global copy-on-write list of readers.
  [source.go:noReader] logs `slog.Warn` once when no reader is registered.
- [wherenames.go:AskWhereNames] Derives a context that holds a mutable
  slot.
- [batch.go:Table] Keeps row pointers and memoized selections for the
  operation.

## Verification
- Run: `cd contrib/graphql && go test ./veloxgql/internal/gqlcore/...`
