# 192. GraphQL inputs stay in the generated package

Status: accepted, 2026-12-02.

## Context

velox-graphql writes each entity's order, where, create and update inputs
into the gen package, in `<entity>_gql.go`, beside the entity. The question
was whether writing them to a package of their own, `gen/input`, would cut
build time or run time.

## Measurements

The generated package alone, cold, with its dependencies warm, `-p=2`, on
darwin/arm64 (M3 Max), from `bench/scale`'s `-graphql` model at 500 entities
(`generate` in `bench/scale/main.go`, written with `tempmod.WriteGraphQL`
and `velox-gen -plugin velox-graphql`). One file of the package was
changed before each build, so only the package was rebuilt. User CPU:

| gen package | CPU |
|---|---|
| with the GraphQL files | 28.6 s |
| without any `*_gql.go` | 16 s |
| where fields and order-enum methods removed | 26.2 s |

With `graphql.Mutations()` added to every schema, the create and update
inputs are 75 more lines per entity: 34.1 s with them, 27.7 s without. That
model has four fields and no edge field in an input, so a real schema costs
more, in proportion to its fields and edges.

- All GraphQL code: about 12 to 17 s of the package's 28 to 33 s.
- Where and order inputs: about 2.4 s.
- Create and update inputs: about 6.4 s.
- Together the inputs are about 9 s of the 200 s a cold 500-entity build
  costs, under 5%.

The machine was shared and its load varied from 12 to 40, so the figures
carry a few seconds of noise. The numbers repeat across rounds; the
ordering of the rows does not change.

## Decision

- The inputs stay in the gen package, as ent's gql inputs stay in the `ent`
  package (entgql v0.7.0 writes `gql_where_input.go`,
  `gql_mutation_input.go` and the rest there).
- No generated-code change; `GeneratedCodeIsVersionN` stays.

## Consequences

- A split compiles the same code, so it saves no total CPU. `input` would
  build after gen, and the application's gqlgen package needs both, so the
  critical path does not shrink. Only a service that imports gen and never
  serves GraphQL would skip about 9 s of CPU, at 500 entities.
- Run time is the same: a split moves the code and does not change it.
- A split needs an import cycle broken. `Post.Tags` takes `*LabelOrder` and
  `*LabelWhereInput` and returns `*LabelConnection`, and gqlgen finds an
  edge by the method on the entity (0043), so gen would import `input`,
  while `PostWhereInput.Pred` and `Setters` need gen's `Post` and `postType`.
  Breaking it moves `Pred`, `Predicate` and `Setters` out of the input types,
  which changes the one-line `SetInput(input)` of 0062, and bumps
  `veloxgql.GeneratedCodeIsVersionN`, as 0045 and 0062 did for a change to
  the inputs' shape.
- What would cut the build is less code, not another package. `Setters`
  is unrolled Go where `WhereInput` is a struct and one call into
  `gqlgraph`. A descriptor-driven `Setters` would save most of the 6.4 s and
  put reflection on every mutation. Do it only when a benchmark shows
  mutation latency does not matter.

## Rejected

- `gen/input`: no saving and an API change, as above.
- Moving the whole GraphQL layer out of gen: the same cycle, and gqlgen
  would need field resolvers or wrapper types in place of the methods on
  the entity. It would take 12 to 17 s of CPU, at 500 entities, off the
  services that do not use GraphQL. Revisit it when a project that shares
  one gen package between GraphQL and other services reports that cost.
