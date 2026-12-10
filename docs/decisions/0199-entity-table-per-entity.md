# 199. An entity table per entity

Status: accepted, 2026-12-10. Amends 0081.

## Context

0081 gave a package with behaviour one `velox.EntityTable` of every entity,
and every descriptor of the package named it. A condition by name finds its
target there when its statement runs. The table names every entity's
`VeloxMeta`, so it defeats the linker's dead-code elimination: a binary that
uses one entity of a 500-entity package links all 500, as soon as any
entity of the package lists a tenant mixin. `EdgeTo[T]` names its target
only by type for the same reason.

0081 kept the one table because a rule in a shared package may take its
names from configuration, which velox-gen cannot read. That holds only for
such rules. velox-gen already reads every constant name a behaviour gives
`HasEdge`, `HasEdgeWith`, `FieldInSelect` and `FieldInSelectRaw`, to check
it (`CheckBehaviour`), and it can tell when it cannot see a name.

The table has three readers in the engine. A condition by name looks up a
relation's target by Go type, or an entity by name or table, in the table
of the entity it is resolved against: the statement's entity, the
behaviour's entity, the target of a `HasEdgeWith` or `FieldInSelect` for the
conditions inside it, and a Via's target for its `Where`. `velox.Entities`
lists every entity. The test factory (0193) finds each to-one relation's
target, to make a parent row.

## Decision

- Each descriptor names a table of the entities its own entity's
  conditions by name need, `Entities: commentEntityTable`, or no table. The
  table holds the target of each constant name that the entity's own and
  its mixins' Policy, Hooks and Interceptors, and the `Where` of a Via to
  it, give. A condition inside `HasEdgeWith` or `FieldInSelect` is resolved
  against its target, so its names go in the target's table. Typed
  conditions need no table.
- velox-gen gives every descriptor the package's table of every entity, as
  0081 did, when it cannot tell what some behaviour names
  (`EntityTables.Open`):
  - a relation or an entity named by a value it cannot read, or the
    `Where` of a Via it cannot name;
  - an object of a package it did not read from source that imports velox
    and is neither velox's nor the standard library's: a shared rule
    package;
  - a method of an interface that is neither velox's nor the standard
    library's, whose implementations it does not know;
  - a read of a struct field that holds a func or an interface, of a
    struct that is neither velox's nor the standard library's: a mixin's
    field the schema sets;
  - a behaviour method declared in a package it does not read, or a mixin
    whose type has no name.
  One such use opens every table of the package: the target of a
  `HasEdgeWith` resolves the conditions inside it in its own table, so an
  unknown name can reach any entity's.
- A behaviour that names a type of a package read from source reaches the
  type's methods, which an interface may call, as a privacy rule's are. A
  schema or mixin type reaches none: velox reads their behaviour methods as
  roots. A behaviour method the schema type has through an embedded struct
  is a root too.
- The package's table of every entity stays in `velox.go`. Each entity's
  new `VeloxEntities` method returns it. `velox.Entities` and
  `veloxtest.Create` call the method through an interface assertion
  (`engine.FullTable`), so only a binary that calls them links every
  entity. The factory carries the table in its context, and the parent rows
  it makes are found in it; without one, it reads the entity's own table,
  as a hand-written descriptor's.
- A condition by name that application code gives, with names from
  configuration (0137), finds its target in the entity's own table, then
  in the table of every entity that `velox.LinkEntities[E]()` registered
  for E's package, process-wide, as `FilterEntity.HasColumn` reads
  process-wide metadata (`engine.LinkTable`). The call is the program's
  choice to link every entity; a program that does not make it links only
  what it uses. Without either table the statement fails naming
  `LinkEntities` and the typed `Rel.Has`.
- A table lists its entities in a function of its own, which the table's
  function names as a value. A `VeloxEntities` that called a function
  holding the list inline carried the list into every entity's export
  data: 173 KB more for `internal/testmodel`'s 18 entities, against 14.7 KB
  with the separate function.
- `velox.GeneratedCodeIsVersion36` replaces Version35.

## Consequences

- `TestBehaviourServiceLinksOnlyItsEntities` (bench/scale) builds ten
  entities that list a mixin with a Policy, E3's naming `prev` by
  `HasEdge`. A service that queries E0 and E3 links E0, E2 and E3. With the
  name read from a function, every table opens and the service links all
  ten, as every such service did before.
- A condition by name in application code finds only the entities its
  entity's table holds, unless the program calls `velox.LinkEntities`.
  `internal/apitest`'s `TestMain` calls it for testmodel, whose
  `TestRunTimeColumnNames` (0137) and FieldInSelectRaw tests name targets
  from application code; `TestLinkTable` (internal/engine) covers the
  lookup before and after it.
- A package whose behaviour calls a shared rule package keeps 0081's
  cost. Its gain needs the rules' names in the schema package or a mixin
  velox-gen reads.
- The linker keeps every exported method of a reachable type when a binary
  calls a method by a name it cannot read, as `text/template` does. Such a
  binary keeps `VeloxEntities`, and so every entity of the package, as it
  keeps every generated method already.
- `internal/testmodel` grows by 14.7 KB of export data, 0.26%; its compile
  time is within the noise (three runs each of 0.44 to 1.02 s before and
  0.32 to 1.01 s after).
- `TestEntityTables` (internal/codegen) covers what each table holds and
  each reason that opens them; the e2e tests run the narrow tables on
  SQLite.

## Rejected

- A table threaded through resolution, the root statement's for every
  nested condition, so that one opaque behaviour opens only its own
  entity's table. It changes every resolution path for a gain only in
  packages that call shared rules, and an opaque entity's full table links
  every entity whenever that entity is used anyway.
- A generated `AllEntities` function and a `velox.Entities` that takes a
  table. The factory finds the table from E alone, which needs a method.
- A fallback to the entities whose metadata the process has built, as
  `HasColumn` reads them. Whether a name resolves would depend on what ran
  before, not on the program.
- Required parents in each entity's table, for the factory. It links the
  chain of required relations into every binary for a test helper.
