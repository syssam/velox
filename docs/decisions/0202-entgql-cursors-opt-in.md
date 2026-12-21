# 202. entgql cursors are opt-in

Status: accepted, 2026-12-21. Amends 0156.

## Context

0156 made every connection read a msgpack cursor, entgql's format, beside
velox's own: `veloxgql.Cursor`'s `UnmarshalGQL` keeps such text in `Key`
when velox's format fails, and the connection reads its key and values as
the current order's. That serves one case, a client that was paging an
entgql server when the application moved to velox. Every other server
took a second, hand-decoded cursor format from any client for nothing.
Such a cursor names no type and no order, so a connection can only check
that its number of values fits.

## Decision

- `veloxgql.WithEntgqlCursors()` is a DB option, held as `WithLimits`
  holds limits: every DB derived from the DB has it.
- A connection on a DB without it refuses a msgpack cursor with
  `ErrBadCursor` ("an entgql cursor, which this server does not read"),
  before it reads anything. With it, the cursor is read as 0156 says.
- `UnmarshalGQL` still keeps the msgpack cursor: a scalar has no DB, and
  the connection's query names the DB that decides.
- The reader is internal (`gqlcore.EntgqlCursors`); the option is the only
  new name.
- Cursors are written in velox's format either way.

## Consequences

- An application moving from entgql gives its DB the option for as long as
  its clients may hold an entgql cursor, then drops it.
- No generated code changes.
- Tests: `TestMsgpackCursor` (refused without the option), `TestParity`,
  `TestOldVeloxAPI`.
