# 185. velox-graphql does not warn of filters and orders on a directive's field

Status: accepted, 2026-11-27. Supersedes 0156's section "Directives that do
not reach predicates or orders".

## Context

0156 made an application directive reach the object type's field only, and
warned of every field that carries one and still has where predicates or an
order value:

```
Post.email has @admin, but its where predicates are not guarded by it;
drop graphql.WhereOps or graphql.WhereInput, or guard the field another way
```

`graphql.OrderUnguarded` could accept the order half. Nothing could accept
the where half.

nextapp (a large multi-tenant CRM/ERP on velox) got this warning 145 times on
every generation. In nextapp:

- Its `@sensitive` controls no access: it masks log output and records a
  PII-read audit entry.
- Access to a field, including to filtering and ordering by it, is the
  application's field control, which refuses a `where` or `orderBy` key on a
  field the caller may not see.
- Searching customers by email and phone is the product, so dropping the
  predicates was not an option.

The warning assumed every application directive is an access guard. When it
is not, the warning can only be lived with, and 145 permanent warnings hide
the one that matters.

The precedents do not warn either:
- entgql, the plugin velox-graphql follows, has only per-field opt-outs
  (`entgql.Skip(SkipWhereInput)`, `SkipOrderField`), and velox-graphql has
  the same (`graphql.Skip`, no `WhereOps`).
- Hasura and PostGraphile tie filtering to the permission system or to a
  per-column opt-in, not to directives.

## Decision

The warning goes. Which caller may filter or order by a field that carries a
directive is the application's access control. velox-graphql does not judge
it: the field-level directive, the entity's `velox.Policy` and the
application's own checks do.

Kept:
- The refusal of `graphql.OrderField` on a field with an application
  directive, unless `graphql.OrderUnguarded` allows it. It is an error with
  an explicit opt-in, so it is never permanent noise, and an annotated order
  is a choice the schema makes on purpose.
- The refusals on edges (`OrderVia`, `OrderField` on an edge with a
  directive).

Under `orderfields=all`, which orders such a field without refusing it,
`OrderUnguarded` now changes nothing. Its only effect there was to silence
the warning. (Amended 2026-12-10, below.)

## Amendment, 2026-12-10: orderfields=all leaves a guarded field out

The paragraph above made `orderfields=all` order every field with an
application directive. An order is not a filter the application's field
control sees as a field: the cursors carry the field's value, and a client
can binary-search a hidden value by where a node sorts. Hasura refuses an
order by a column the role cannot select.

So under `orderfields=all`:

- A field with an application directive is left out of the order enum,
  without a warning.
- `graphql.OrderUnguarded` on it lists it, under `OrderField`'s name or
  its upper snake case name. Alone, it is no longer "says nothing" there.
- `graphql.OrderField` on it without `OrderUnguarded` is refused, as under
  `orderfields=annotated`.
- `OrderUnguarded` without `OrderField` on a field with no application
  directive says nothing and is refused.

An application whose directives guard no reads (nextapp's `@sensitive`)
adds `graphql.OrderUnguarded()` to each field it orders by. Its order enum
loses those values until it does. Test: `TestOrderFieldsAll`. (Amended
again 2026-12-10, below.)

## Amendment, 2026-12-10: OrderUnguarded is gone; OrderField opts in

`graphql.OrderUnguarded` is removed. entgql has no such annotation: an
`entgql.OrderField` on a field is the schema's choice to order by it, and
that choice is the opt-in. The second annotation said the same thing
twice. nextapp needed a converter rule to add it to every field it orders
by, which is noise, not a decision.

Now:

- Under `orderfields=annotated`, the default, `graphql.OrderField` on a
  field with an application directive is accepted, without a refusal or a
  warning. A connection's cursors carry the order field's value, so
  ordering by a field reveals it to whoever can page the connection; the
  docs say so.
- Under `orderfields=all`, a field with an application directive is left
  out of the order enum unless it has its own `graphql.OrderField`, which
  lists it under that name.
- `graphql.OrderVia` and `graphql.OrderField` on an edge with an
  application directive, and `OrderVia` to a target field with one, are
  accepted: the annotation is the opt-in. The other refusals (json, bytes,
  sensitive, `Skip`, to-one and to-many edges) stay.

This replaces the "Kept" refusals in the Decision. Tests:
`TestOrderFieldUnderDirective`, `TestOrderFieldsAll`, `TestOrderVia`,
`TestOrderCount`.

## Amendment, 2026-12-21: OrderVia to a guarded field needs its OrderField

`graphql.OrderVia` is the owner's annotation, but the field it orders by
is the target's. A directive the target puts on that field guards it in
the target's type; an `OrderVia` from another entity put the field's
values in the owner's cursors and order past it, without the target's
choice. Now `OrderVia` to a target field with an application directive is
refused unless that field has its own `graphql.OrderField`, the target's
opt-in, as under `orderfields=all`. A directive on the edge stays the
owner's, and the `OrderVia` opts in. Test: `TestOrderVia`.

## Consequences

- No output changes: the warning never changed the SDL.
- An application whose directives are access guards and that filters on
  their fields gets no reminder from the generator. It should leave those
  fields without predicates (`graphql.Skip(graphql.SkipWhereInput)`, no
  `WhereOps`), as under entgql.
