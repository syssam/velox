# graphqlgo

## Overview
The adapter for the code velox-graphql generates under
`engine=graphql-go`. It covers the reader of graphql-go's context that
generated code needs, the scalars, and an error presenter. It imports no
gqlgen. The runtime it adapts to is [`veloxgql`](../EGM.md) and
[`gqlgraph`](../gqlgraph/EGM.md).

## Interface
- [scalar.go:Scalars] A `graphql.SchemaOption` binding `Time`, `UUID`,
  `Bytes` and `Uint64`, and `Int` to `int8`, `int16`, `uint8`, `uint16` and
  `uint32`.
- [scalar.go:ScalarsOnly] Binds only the named scalars, plus the small
  ints.
- [presenter.go:ErrorPresenter] `ErrorPresenter(log)`: client-safe errors
  through `veloxgql.Present`. Internal errors are logged.
- [source.go:source] Registered with `gqlcore.Register` in `init`. It gives
  generated code the field, its selection and a batch table per operation.

## Invariants
- [presenter.go:presenter] Only an error that is itself a `*graphql.Error`
  or `*gqlerror.Error` passes through unchanged. Others show
  `veloxgql.Present`'s code and message. An internal error is logged unless
  it is a recovered panic, which graphql-go has already logged
  ([presenter.go:recoveredPanic]). A request cancellation goes to
  `slogCanceled` (debug) only when `log` is nil. With a non-nil `log` it is
  dropped, and `log` is not called for it.
- [scalar.go:ScalarsOnly] Panics on a name other than Time, UUID, Bytes or
  Uint64.
- [scalar.go:bytesScalar] A nil `[]byte` is written as null.
  [scalar.go:uint64Scalars] Uint64 is a decimal string, bound to both
  `uint64` and `uint`. [scalar.go:decodeUint] refuses a value that does not
  fit a platform's `uint`.
  [scalar.go:decodeInt] Small ints must fit int32 and their own range.
- [source.go:source.Field] A leaf field has no key or selection, so it
  reads alone and reads every column. Aliases batch apart.
- [source.go:init] At program start the package only registers its source
  with `gqlcore`. It opens nothing and starts no goroutine
  ([doc.go:package graphqlgo]).

## Side Effects
- [source.go:init] Registers a global source in `gqlcore`.
  [source.go:tableOf] Stores one batch table per operation (and per
  subscription event) in graphql-go's operation context.
- [source.go:source.Wait] Parks the goroutine in the operation's wave
  coordinator. The batch's reader unparks it, not the goroutine (gqlcore's
  `load.release`), so a woken waiter never leaves the wave looking idle.
- [presenter.go:slogInternal] [presenter.go:slogCanceled] Log with `slog`
  when no log function is given.

## Verification
- Run: `cd contrib/graphql && go test ./veloxgql/graphqlgo/...`
