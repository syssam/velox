# 188. Edge setters take keys of the target's key type

Status: accepted, 2026-11-30. Amends 0044: `Rel.Add(keys ...any)`,
`Remove(keys ...any)` and `Set(key any)` take typed keys, by 0162's
marker.

## Context

0044 gave a relation handle `Add(keys ...any)`, `Remove(keys ...any)` and
`Set(key any)`, and the write converted each key to the target's key type.
So `Posts.Tags.Add(ids...)` with `ids []int64` did not compile, while
`Add(ids)` without `...` and `Add(tag)` did, and failed only when the
statement ran. `gqlgraph.IDs` returned `[]any` for the generated inputs to
spread. ent's `AddTagIDs(ids ...int)` is typed.

0162 gave every entity whose key is one column an empty
`VeloxKey(K)` method, from which `Query.IDs` infers K.

## Decision

- `func (r Rel[E, T]) Set[P keyed[T, K], K any](key K) Setter[E]`,
  `Add[P keyed[T, K], K any](keys ...K)` and `Remove` alike: K is T's key
  type, inferred from T's `VeloxKey` as `IDs` infers it. An untyped
  constant takes it, so `Add(1, 2)` compiles; a slice, an entity, a key of
  another type or a type argument does not.
- A target whose key has more than one column has no `VeloxKey`, so its
  Set, Add and Remove do not compile, as its `IDs` does not (0162). No
  untyped path is kept: velox-gen gives a composite key only to a join
  entity it writes itself, and no schema edge can point at one: an edge
  schema's key is its one-column id.
- `gqlgraph.IDs[K](at, ids []K)` returns `[]K`. velox-graphql's generated
  `rel.Add(ids...)` reads the same, so generated code does not change and
  neither `GeneratedCodeIsVersion` moves.
- The write still converts a key to the owner's foreign key's Go type for
  Set, and checks it under the target's Read policy, as 0044 says.

## Consequences

- A wrong key moves from run time to compile time; `repocheck`'s
  `TestEdgeSettersAtCompileTime` pins the refusals. The run-time tests of
  a nil, pointer or text key go, as such keys no longer compile.
- A hand-written entity used as an edge target needs `VeloxKey`, as for
  `IDs`.
- Call sites that built `[]any` pass the typed slice with `...`.
- Compile cost: a package with three call sites (Set, Add, Remove) on two
  relations of examples/relations is 669092 bytes, against 671174 before;
  the call sites' own cost over a package with only `Clear` is 80372
  bytes against 74148, and that package fell from 597026 to 588720 bytes,
  as `edgeSetter` no longer instantiates `slices.Clone`.
  `TestGenericTypesCompileSmall`'s `Rel` row is unchanged.

## Rejected

- Keeping `...any` beside a typed `AddIDs`: two names for one setter, and
  the untyped one still compiles a wrong key.
- `Rel[E, T, K]`: every generated relation and every signature that names
  a Rel changes, for three methods.
