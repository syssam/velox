# 190. Narrow reads a field that returns an interface or a union

Status: accepted, 2026-12-01. Amends 0189: there is one `Narrow`, and
`NarrowIn` goes.

## Context

0189 added `Narrow` for a field that returns the type or its connection, and
`NarrowIn` for a field that returns an interface or a union the type belongs
to, such as a federation subgraph's `_entities`. The caller chose between
them, because velox could not tell from a field's type name whether the field
was abstract. A wrong choice read every column, which is slower and not
wrong, but it was easy to make, and `NarrowIn` read like SQL's `IN`.

graphql-go keeps the selection of an abstract field per possible object type.
It now says so: `Selection.IsAbstract` and `Selection.Includes(typeName)`.

## Decision

- `gqlcore.Abstract` is a `Selection` with `Includes(typ)`. graphql-go's
  selection answers from its plan, which keeps one selection per possible
  type. gqlgen's, which works without the server's schema, answers true when
  a field of the selection, through its fragments, is selected on the object
  type `typ`: the validator gave that field the definition of `typ`, so a
  fragment on `typ` is valid there.
- `Selected` reads a field that returns neither `typ` nor its connection when
  its selection is an `Abstract` that includes `typ`, by the fields of the
  fragments on `typ` and on the interfaces it implements. A source that is
  not an `Abstract` reads every column there, as before.
- `NarrowIn`, `gqlgraph.NarrowIn` and `gqlcore.SelectedIn` are removed.
  velox-graphql writes `Narrow` alone, with a comment that names the union
  case. `veloxgql.GeneratedCodeIsVersion33`.

## Consequences

- A field of another concrete type that selects a field named as `typ`'s is
  not read as `typ`'s: `Includes` is false for a concrete parent
  (`TestNarrowOtherType`).
- A member of the union that no fragment names is included too under
  graphql-go, so its narrowed query reads the key and the foreign keys. Under
  gqlgen it is not known to be in the union, and its query reads every column:
  gqlgen's answer is exact where a fragment names the type, as a federation
  `_entities` fetch does, and false otherwise, which is the safe side
  (`TestSelectedUnion`, `TestSelectedOtherType`). A fragment on an interface
  alone does not tell gqlgen which concrete type the field returns.
- veloxgql needs a graphql-go that has `Selection.Includes`.
- Rejected: detecting an abstract field by calling `ForType` with a name that
  no type has. It depends on `ForType` returning the selection itself for a
  concrete parent, and takes an empty concrete selection for an abstract one.
