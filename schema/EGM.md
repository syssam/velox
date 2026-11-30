# schema

## Overview
Package `schema` is the root of velox's ent-style schema DSL: the
`Interface` a schema implements, the embeddable no-op `Schema`, and the
`Field`, `Edge`, `Index`, `Mixin` and `Annotation` contracts. Declarations
are plain data that velox-gen reads through `schema/load`; nothing runs at
program start. A schema or mixin may also declare `Policy()`, `Hooks()` and
`Interceptors()` (ADR 0040) (`[doc.go:package doc]`).

## Interface
- `[schema.go:Interface]` (`Type`, `Fields`, `Edges`, `Indexes`, `Mixin`,
  `Annotations`) and `[schema.go:Schema]` (no-op defaults, embedded by value).
- `[schema.go:Field]`, `[schema.go:Edge]`, `[schema.go:Index]` (each
  `Descriptor() *desc.X`), `[schema.go:Mixin]`.
- `[schema.go:Annotation]` (= `desc.Annotation`, `Name() string`) and
  `[schema.go:Merger]`.
- `[schema.go:FieldDescriptors]` for generated code.
- `[annotations.go:Comment]` / `[annotations.go:CommentAnnotation]`.
- Child contracts:
  - [`./field/EGM.md`](./field/EGM.md) - typed field builders.
  - [`./edge/EGM.md`](./edge/EGM.md) - relation builders.
  - [`./index/EGM.md`](./index/EGM.md) - index builder.
  - [`./mixin/EGM.md`](./mixin/EGM.md) - mixin base and time mixins.
  - [`./load/EGM.md`](./load/EGM.md) - turns schema values into the model
    JSON.
  - [`./internal/EGM.md`](./internal/EGM.md) - descriptor data the builders
    fill.

## Invariants
- `FieldDescriptors` panics when the schema (mixins first, then its own
  fields) has no field of a requested name: the generated code is older than
  the schema (`[schema.go:FieldDescriptors]`).
- Two annotations of one name on one element merge only if the later
  implements `Merger`; otherwise the later replaces the earlier
  (`[schema.go:Annotation]` doc).
- A schema is an exported, non-generic struct of the schema package; an
  unexported struct is never a schema (`[schema.go:Interface]` doc).
- Mixins are read one level deep, and behaviour order is mixins first, then
  the schema's own. Policies are ANDed and hooks run in order
  (`[schema.go:Mixin]` doc, `[doc.go:package doc]`; enforced by velox-gen
  and `schema/load`).
- velox-gen refuses a behaviour method of another shape, and a schema package
  that imports the generated package (`[doc.go:package doc]`).

## Side Effects
- None.

## Verification
- Run: `go test ./schema/...` (from the repo root)
