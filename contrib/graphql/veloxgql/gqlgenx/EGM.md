# gqlgenx

## Overview
The gqlgen adapter for the code velox-graphql generates. It holds the
reader of gqlgen's context that generated code needs, the function
marshalers that gqlgen.yml names, and opt-in pieces for a public server: a
mutation transaction, request, cost and response limits, a body limit, an
error presenter and quiet validation. The runtime it adapts to is
[`veloxgql`](../EGM.md) and [`gqlgraph`](../gqlgraph/EGM.md).

## Interface
- [reader.go:reader] Registered with `gqlcore.Register` in `init`. It tells
  generated code which field a resolver resolves, what it selects
  ([source.go:selection.On]), whether a type is among the possible types of
  its parent ([source.go:selection.Includes]), and the batch of its root
  field. A server
  links the package through what its gqlgen.yml binds (such as `Int64ID`)
  or by importing it (a blank import, or a call such as `Harden`).
  velox-graphql refuses a gqlgen.yml that binds none, or a package it finds
  none for, unless `gqlgenx=linked` says the server links it.
- [harden.go:Harden] `Harden(srv, db)` applies `RequestLimit`, `CostLimit`,
  `ResponseLimit`, `ErrorPresenter(nil)`, `SetDisableSuggestion(true)` and
  `QuietValidation(db)`.
- [limit.go:RequestLimit] Extension `VeloxRequestLimit`: checks the raw
  document and variables before parsing.
- [limit.go:CostLimit] Extension `VeloxCostLimit`: refuses an operation over
  `MaxCost` or `MaxIntrospectionCost` before any resolver.
- [budget.go:ResponseLimit] Extension `VeloxResponseLimit`: enforces
  `MaxResponseBytes`, `MaxErrors` and `Timeout`.
- [body.go:MaxBodyBytes] HTTP middleware capping a request body and each
  websocket message.
- [cost.go:Cost] The cost of an operation, computed by
  [`internal/cost`](../internal/cost/EGM.md). A generated edge, marked
  `@goField(batched: true)`, is charged once for its level. An object field
  the application resolves, without the marker, is charged once for each row
  of its parent, and each statement below it once for each value it returns.
  A scalar or enum field is not charged for a statement.
- [transactioner.go:Transactioner] Extension `VeloxTransactioner` with `DB`
  and `Options`: runs each mutation operation in one transaction.
- [presenter.go:ErrorPresenter] [presenter.go:PresenterOption]
  [presenter.go:OnCanceled] Client-safe errors with codes. Internal errors
  are logged.
- [validation.go:QuietValidation] gqlparser's rules without suggestions,
  capped at `MaxErrors`.
- [id.go:MarshalInt64ID] [id.go:UnmarshalInt64ID] The ID scalar of an int64
  key. [marshal.go:MarshalTime], `MarshalUUID`, `MarshalUint64`,
  `MarshalUint`, `MarshalBytes`, `MarshalFloat32` and their `Unmarshal`
  pairs are the function marshalers.
- Child: [internal/request](./internal/request/EGM.md).

## Invariants
- [body.go:MaxBodyBytes] Panics when n < 1. [body.go:refuseBody] An
  over-limit body gets HTTP 413 with `ErrRequestTooLarge` and
  BAD_USER_INPUT. [body.go:bodyLimit] Websocket compression is turned off,
  so counted sizes are sent sizes. [body.go:wsLimitConn.Read] An over-limit
  message closes the connection with code 1009.
- [budget.go:responseLimit.InterceptOperation] A query's or mutation's
  responses (including `@defer`) share one count and one Timeout. Each
  subscription event is counted alone, with no Timeout.
- [budget.go:response.stop] The first stop reason wins and cancels running
  fields. [budget.go:responseLimit.finish] A stopped response becomes
  `data: null` and one error: `CodeTooCostly` (bytes or errors) or
  `CodeTimeout`. A stop for errors keeps the first `MaxErrors` errors
  before it.
- [budget.go:response.expired] Only the limit's own Timeout counts. An
  application, request or transaction deadline does not.
- [transactioner.go:Transactioner.Validate] A nil DB, or
  `TxRetryRolledBack` above 0, is refused.
- [transactioner.go:Transactioner.InterceptResponse] Only a mutation's first
  response is transactional. Any error, a response limit stop or a panic
  rolls back. `TxRetryRolledBack(0)` is appended last.
  [transactioner.go:mutation.serial] Mutation fields resolve one at a time.
- [presenter.go:ErrorPresenter] A coded error shows its code and text.
  Otherwise [presenter.go:present] decides. It uses `veloxgql.Present`,
  except that gqlgen's `*graphql.IntegerError` (overflow or sign) becomes
  BAD_USER_INPUT with gqlgen's text. Anything else is
  INTERNAL_SERVER_ERROR "internal error" and is logged. An application
  `*gqlerror.Error` with no wrapped `Err` and no code passes through
  unchanged, and is logged only when it has internal leaves. An error that
  `ResponseLimit` does not admit is dropped. A zero `PresenterOption`
  panics. [presenter.go:introspectionOff] Disabled introspection is a
  validation error that is not logged.
- [validation.go:quietValidation] At most `MaxErrors` errors, then one
  "over N validation errors" message.
- [id.go:UnmarshalInt64ID] Takes a decimal string or an integer only.
  [marshal.go:MarshalFloat32] Inf and NaN are written as null.
- [source.go:collect] A fragment on an abstract type that the object does
  not implement makes the selection unreadable, so all columns are read.
- [reader.go:init] At program start the package only registers its reader
  with `gqlcore`. It opens nothing and starts no goroutine
  ([doc.go:package gqlgenx]).

## Side Effects
- [reader.go:init] Registers a global reader in `gqlcore`.
  [reader.go:rootOf] keeps per-root state in a global `sync.Map`, which
  `runtime.AddCleanup` cleans up.
- [transactioner.go:Transactioner.InterceptResponse] Begins and commits or
  rolls back a DB transaction.
- [presenter.go:slogInternal] Logs internal errors with
  `slog.ErrorContext`. Cancellations go to `slog.DebugContext`.
- [body.go:bodyLimit] Replaces `r.Body`, may read the whole body into
  memory, and hijacks websocket connections to count frames.
- [budget.go:responseLimit.InterceptOperation]
  [transactioner.go:Transactioner.InterceptOperation] Wrap the operation's
  resolver middleware and store state in the context.
- [harden.go:Harden] Changes the `handler.Server`.
- [validation.go:quietRules] Builds the rule set once per process.

## Verification
- Run: `cd contrib/graphql && go test ./veloxgql/gqlgenx/...`
- Fuzz: `FuzzWSFrames` checks that `wsLimitConn.read` never panics and, however
  the stream is cut into reads, decides as the whole stream does, with its
  header state in bounds [wsframes_internal_test.go:FuzzWSFrames].
