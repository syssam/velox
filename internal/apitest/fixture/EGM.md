# internal/apitest/fixture

## Overview
Hand-written entities and helpers shared by velox's tests. Two groups of
tests use it: the root package, which reaches velox internals, and
`internal/apitest`, which does not. Other test packages import it too
(`internal/engine`, `internal/integration`, `internal/repocheck`, `scope`,
`scope/scopetest`, `schema/mixin/softdelete`,
`contrib/graphql/veloxgql/gqlgraph`). Its entities
are written by hand as velox-gen would write them, to pin descriptor shapes
the generator does not produce.

## Interface
- Descriptor-model entities: `DAuthor`, `DBook`, `DTag`, `DBookTag`, `DPick`, with `*Descriptor()` functions, `*Meta` (`velox.MetaOnce`) and handle vars (`DAuthors`, `DBooks`, `DTags`) [descriptor_model.go:DAuthor] [descriptor_model.go:DBookTag].
- Descriptor-shape entities: `Dnote`, `Pnote`, `DnoteHook`, `NoteDryRun`, `DryRuns`, and the `PnoteReads`/`PnoteWrites` counters [descriptor_shapes.go:DnoteHook] [descriptor_shapes.go:PnoteReads].
- Behaviour helpers: `OrgPolicy`, `OrgHooks`, `KeyPolicy`, `KeyHooks` (scope-key tenancy), `Trace` [hook.go:OrgPolicy] [hook.go:KeyPolicy] [hook.go:Trace]. `Fns` and `Org` build a `Descriptor.Schema` from functions [fns.go:Fns] [fns.go:Org].
- Interceptor and policy entities: `IOwner`/`INote` with `FilterMode`/`WithFilterMode`, `PolicyMode`/`WithPolicyMode`, `ErrFilter`, `ErrPolicy`, `FilterCalls` [interceptor.go:FilterMode] [interceptor.go:FilterCalls]. `PNote` has INote's table but none of INote's behaviour. Its Policy (Read, Write, Insert, Query, Mutation) and its interceptor call the settable vars `PNoteRead`, `PNoteWrite`, `PNoteInsert`, `PNoteQuery`, `PNoteMut` and `PNoteFilter`, and allow when a var is unset [policydb.go:PNote] [policydb.go:PNoteRead].
- Other exported helpers: `IJoin` (the join entity of `IOwner.Tagged`), `Ints`, and the handle vars `IOwners`, `INotes`, `PNotes`, `SOwners`, `SDocs`, `JDocs` [interceptor.go:IJoin] [json.go:Ints] [softdelete.go:SOwners].
- JSON: `JDoc`, `JList`, `JShape`, `JFull`, `Bound`, `SameArgs`, `ShowArgs`, `WrapWords`/`UnwrapWords` [json.go:JShape] [json.go:Bound] [json.go:SameArgs].
- Hook helpers: `ErrRefused`, `HookRefuses` (DBook's delete hook returns `ErrRefused` while it is true), and the context keys `BlankName`, `TouchCreated` and `RenameTo` that DAuthor's hook reads, with the time `SomeTime` [hook.go:ErrRefused] [hook.go:BlankName] [hook.go:SomeTime]. DAuthor's Insert policy refuses the name "mallory" [hook.go:DAuthor]. `ErrEmptyName` is the error a DAuthor save returns for an empty name [descriptor_model.go:ErrEmptyName].
- Policy answers by context: `PnoteKey` and `PnoteWriteKey` carry a `PnoteAnswer` that Pnote's read and write policies return; `DryRunsKey` carries a `DryRuns` [descriptor_shapes.go:PnoteKey] [descriptor_shapes.go:PnoteWriteKey] [descriptor_shapes.go:DryRunsKey]. `Pn` holds Pnote's handles [descriptor_shapes.go:Pn].
- Soft delete: `SOwner`, `SDoc`, `SoftDeleteDDL` (SQLite DDL with a partial unique index over live rows) [softdelete.go:SoftDeleteDDL].
- `Entities(links...)` builds a `Descriptor.Entities` table on first use [entities.go:Entities].

## Invariants
- `OrgPolicy` confines an entity to the context's `testmodel.Org` by column `org_id`. Read requires the value, and Insert refuses a row whose column differs [hook.go:OrgPolicy] [hook.go:KeyPolicy].
- Handles mirror what velox-gen writes (for example JSONCol and NullJSONCol), so tests exercise generated shapes [json.go:JDocs].

## Side Effects
- Package-level mutable test state: `Trace`, `FilterCalls`, `PnoteReads`, `PnoteWrites`, `HookRefuses` and the six `PNote*` function vars. Tests that read or set them must not run in parallel with each other [hook.go:Trace] [interceptor.go:FilterCalls] [descriptor_shapes.go:PnoteReads] [hook.go:HookRefuses] [policydb.go:PNoteRead].

## Verification
- Run: `go test ./internal/apitest/... .`
