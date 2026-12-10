# veloxgql

## Overview
The engine-neutral runtime that velox-graphql's generated code binds to. It
holds connection cursors, the scalars and `OrderDirection`, the decoding of
stored where documents, error codes with a client-safe `Present`, per-DB
request limits, and `Batch`. It imports no GraphQL engine. The calls only
generated code makes are in [`gqlgraph`](./gqlgraph/EGM.md). The engine
adapters are [`gqlgenx`](./gqlgenx/EGM.md) (gqlgen) and
[`graphqlgo`](./graphqlgo/EGM.md) (github.com/syssam/graphql-go). Shared
internals are in [`internal`](./internal/EGM.md).

## Interface
- [doc.go:GeneratedCodeIsVersion35] Every generated file references this
  constant, so generated code and the module fail to compile together when
  their versions differ.
- [cursor.go:Cursor] [cursor.go:CursorTerm] The Cursor scalar: a GraphQL
  type, its order terms with values, and the key.
  [cursor.go:EncodeCursor] [cursor.go:DecodeCursor] use base64url JSON of
  version 1.
- [cursor.go:PageInfo] [cursor.go:OrderDirection] (`OrderDirectionAsc`,
  `OrderDirectionDesc`).
- [scalar.go:Time], `UUID`, `Bytes`, `JSON` and `Uint64` are the scalar
  types, with `MarshalGQL` and `UnmarshalGQL`.
- [decode.go:DecodeWhere] Reads a stored where document (a map, `[]byte` or
  `json.RawMessage`) into a generated `*XWhereInput`, keyed by GraphQL
  names.
- [limits.go:Limits] Nineteen caps: `MaxPage`, `MaxList`,
  `MaxFilterDepth`, `MaxFilterWidth`, `MaxFilterNodes`, `MaxOrderTerms`,
  `MaxCost`, `MaxIntrospectionCost`, `MaxTokens`, `MaxFields`,
  `MaxFragments`, `MaxDepth`, `MaxNameBytes`, `MaxLiteralBytes`,
  `MaxVariableNodes`, `MaxErrors`, `MaxBodyBytes`, `MaxResponseBytes` and
  `Timeout`. [limits.go:DefaultLimits] [limits.go:WithLimits] (a
  `velox.Option`) [limits.go:LimitsOf].
- [present.go:Present] Maps an error to a client-safe code and message. The
  codes are `CodeBadUserInput`, `CodeForbidden`, `CodeUnauthenticated`,
  `CodeNotFound`, `CodeTooCostly`, `CodeTimeout` and `CodeInternal`.
- [errors.go:ErrBadCursor], `ErrPageTooLarge`, `ErrBadPagination`,
  `ErrFilterTooDeep`, `ErrFilterTooWide`, `ErrFilterTooLarge`,
  `ErrEmptyWhereInput`, `ErrTooCostly`, `ErrRequestTooLarge`,
  `ErrResponseTooLarge`, `ErrTooManyErrors` and `ErrTimeout` are the
  sentinels, matched with `errors.Is`.
- [batch.go:Batch] `Batch[E](ctx, rows)` groups rows so that the first edge
  resolved on one of them reads that edge for all.
- [narrowing.go:WithoutNarrowing] A `velox.Option` that makes generated
  connections and edges read every column; edges still batch.
  [narrowing.go:Narrows] reports whether a DB narrows (true for nil).

## Invariants
- [cursor.go:DecodeCursor] [cursor.go:decodeBase64] Strict decoding:
  canonical unpadded base64url, version 1, no unknown fields, no trailing
  data. A failure wraps `ErrBadCursor` as BAD_USER_INPUT.
  [cursor.go:Cursor.UnmarshalGQLContext] falls back to entgql's msgpack
  cursor.
- [cursor.go:Cursor.MarshalGQL] Panics when the cursor cannot be encoded,
  so a client never gets a null cursor.
- [limits.go:DefaultLimits] Defaults: `MaxPage` 100, `MaxList` 1000,
  `MaxFilterDepth` 5, `MaxFilterWidth` 100, `MaxFilterNodes` 1000,
  `MaxOrderTerms` 5, `MaxCost` 150000, `MaxIntrospectionCost` 250000,
  `MaxTokens` 15000, `MaxFields` 5000, `MaxFragments` 500, `MaxDepth` 64,
  `MaxNameBytes` 128, `MaxLiteralBytes` 64 KiB, `MaxVariableNodes` 100000,
  `MaxErrors` 100, `MaxBodyBytes` 1 MiB, `MaxResponseBytes` 32 MiB,
  `Timeout` 30s.
- [limits.go:Limits] `MaxCost` bounds the statements too, at 100 each: a
  generated edge's once for its level, as a batch reads it, and an object
  field the application resolves once for each row it runs on. A scalar
  field the application resolves with a statement is not counted
  ([gqlgenx/cost.go:Cost]).
- [limits.go:orDefault] A negative limit panics. Zero means the default.
- [present.go:Present] A coded error keeps its code. Otherwise:
  `scope.ErrNoScope` gives UNAUTHENTICATED, `velox.ErrDenied` or
  `scope.ErrMismatch` gives FORBIDDEN, an edge, validation or constraint
  error gives BAD_USER_INPUT or NOT_FOUND, and anything else gives
  INTERNAL_SERVER_ERROR "internal error". No driver, SQL or entity text
  reaches the client.
- [decode.go:DecodeWhere] An unknown key or a mistyped value is
  BAD_USER_INPUT with the dotted path. `dst` is unchanged on error. Floats
  above 2^53-1 must be written as digit strings ([decode.go:wholeNumber]).
- [scalar.go:Time] and the other scalars unmarshal strictly: RFC 3339 time,
  padded base64 bytes, and Uint64 as a decimal string only.
  [scalar.go:JSON.MarshalGQL] An invalid JSON value is written as null.

## Side Effects
- [decode.go:whereShapes] A global `sync.Map` cache of where-input shapes
  that is never evicted. [decode.go:whereShapeOf] calls the input's
  `Predicate` reflectively with a context from `gqlcore.AskWhereNames`.
- [limits.go:WithLimits] Stores the limits on the DB with `velox.WithValue`.
- [batch.go:Batch] Registers rows in the adapter's per-response batch
  table. It does nothing without an adapter.
- The package has no `init` ([doc.go:package veloxgql]: nothing runs at
  program start). It does no logging and no I/O except writing to the given
  `io.Writer`.

## Verification
- Run: `cd contrib/graphql && go test ./veloxgql/...`
- Fuzz: `go test -run XXX -fuzz '^FuzzDecodeCursor$' ./veloxgql`: `DecodeCursor`
  never panics and fails only with `ErrBadCursor`, and a cursor it decodes
  encodes and decodes again to itself (`[cursor_fuzz_test.go:FuzzDecodeCursor]`).
