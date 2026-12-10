# 200. veloxvet reports edge setters velox refuses and writes to handles

Status: accepted, 2026-12-10.

## Context

Every relation handle velox-gen writes is a `velox.Rel[E, T]`: a to-one
edge, a to-many edge, a many-to-many edge, and a read-only edge.Via
(recursive or not) alike. So each has `Set`, `Add`, `Remove` and
`Clear` ([0044](0044-edge-setters.md)), and a call that velox refuses
for the edge's kind compiles: `Environments.Descendants.Add(id)` (a Via,
[0194](0194-via-edges.md), [0196](0196-recursive-via.md)) or
`Issues.Project.Add(id)` (a key on the owner's row). The statement fails
when it runs.

A generic type per edge kind would refuse them at compile time. It was
rejected: each new generic type instantiated per relation adds to every
schema's build cost, which velox keeps flat.

The handle variables are plain package variables. Code outside the
generated package can assign to one, or to a field of one, and change
every statement that uses it.

## Decision

veloxvet gets an analyzer, `Handles` (`handles`), in
`veloxvet.Analyzers` and so in `cmd/veloxvet`.

- While it runs on the generated package it reads each entity's
  `velox.Descriptor` literal: `PrimaryKey`, the columns' fields and
  nullability (a pointer field, or `Nullable`), and each edge's maker,
  `EdgeTo`, `EdgeBidi`, `EdgeThrough`, `Via` or `RecursiveVia`, with
  its constant columns. A handle variable's `Rel` literal names its edge
  by `I`. The setters velox refuses for that edge, with velox's error
  text from `internal/engine/edgeset.go`, go into a `Handles` fact on
  the variable, so packages that use it are checked too.
- The refusals are velox's own, for its checks in `planSetKey`,
  `resolveEdge` and `fillable`: every setter of a Via; `Set` of a
  many-to-many edge or of an edge whose key is the owner's primary key;
  `Add`, `Remove` and `Clear` of an edge whose key is on the owner's
  row, of a bidirectional one-to-one edge, or whose target column is
  not nullable; `Add` of a key through an edge schema with columns Add
  cannot fill. A condition on the target counts only when the target's
  Descriptor is in the same package. A Descriptor or an edge that is
  not a literal of constants is not read, and nothing is reported for
  it: no false positives.
- A setter is checked on a handle variable's field, directly or through
  `Where`, `OrderBy`, `LimitEach`, `MaxRows` or `With`, which return a
  Rel of the same edge. A Rel in a variable or a parameter is not
  followed. `TestTablesMatchAPI` checks the two method lists against
  `Rel`.
- It reports an assignment (`=`, `op=`, `++`, `--`, a range clause) to
  a handle variable of another package, or to a field of one reached
  without a pointer. The generated package's own code is not reported.
- `//velox:handle-ok` waives a report, by 0176's statement rule; the
  tests of velox's refusals carry it.
- No generated-code change.

## Consequences

The refusals a schema can produce are found by `go vet`, and the
message is the one the statement would fail with. velox's checks and
the analyzer's are two copies; `TestHandles` and the root's tests of
each refusal keep them in step.
