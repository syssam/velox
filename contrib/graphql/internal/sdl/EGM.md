# sdl

## Overview
Renders the GraphQL schema (`velox.graphql`, or one file per entity) of a
velox `plugin.Model`. `build` turns the model into an internal graph of
objects once. `Render*` writes the SDL from that graph, and `Build*` returns
a typed `Surface` that [`gogen`](../gogen/EGM.md) writes the Go from. The
Go names and the SDL names therefore cannot drift. The package does no I/O:
it returns strings, `plugin.File` values, errors and warnings.

## Interface
- [render.go:Render] `Render(m) (string, error)`: the SDL under a zero
  `Config`, without the generated-file header.
- [render.go:RenderConfig] `RenderConfig(m, cfg) (string, error)`: the files
  of `RenderFiles` joined in order.
- [render.go:RenderFiles] `RenderFiles(m, cfg) ([]plugin.File, *Surface,
  error)`: `velox.graphql`, then under `Config.PerEntity`
  `velox_<lower schema>.graphql` per entity in name order
  ([split.go:sharedFile], [split.go:emit.name]), and the Surface.
- [surface.go:Build] [surface.go:BuildConfig] The Surface without the
  gqlparser check. [surface.go:RenderSurface] The joined SDL and the Surface
  from one build.
- [surface.go:Surface] `Types []*Type` and `Warnings []string`.
  [surface.go:Type], [surface.go:Field], [surface.go:Edge],
  [surface.go:Enum], [surface.go:Getter], [surface.go:OrderValue],
  [surface.go:InputField] and [surface.go:WhereField] are data records that
  gogen reads. The kinds are [surface.go:InputKind] (`InputValue`,
  `InputClear`, `InputEdgeID`, `InputEdgeIDs`, `InputAddIDs`,
  `InputRemoveIDs`, `InputClearEdge`), [surface.go:EdgeKind] (`EdgeUnique`,
  `EdgeList`, `EdgeConnection`) and [surface.go:WhereKind] (`WhereNot`,
  `WhereAnd`, `WhereOr`, `WherePred`, `WhereHas`, `WhereHasWith`).
- [options.go:Config] The options: `Names`, `Filters`, `Node`, `IDOps`,
  `OrderFields`, `QueryFields`, `Optional`, `RequiredEdges`, `InputKeys`,
  `JSONTypes`, `WhereWhitelist`, `GraphQLGo`, `Package`, `PerEntity`,
  `Entities` and `AppTypes`. [options.go:Config.SetOption] sets one string
  option by key. [options.go:OptionHelp] lists them with the default first.
  [options.go:Config.SchemaNames], [options.go:Config.LenientFilters] and
  [options.go:Config.NodeOn] are the predicates.
- [check.go:Check] `Check(sdl, others...) (*ast.Schema, error)` validates
  SDL with gqlparser.
- [enums.go:Enums] [enums.go:EntityEnums] The enum fields per entity, for
  `only=enums`.
- [input.go:SkipsCreate] Reports whether a field's annotation leaves it out
  of the create input.
- [order.go:CountOrderDoc] The prefix of a count-order enum value's
  description, which veloxgql's cost model reads.
- What is emitted ([render.go:vocabulary], [render.go:writeObject]): the
  scalars `Time`, `UUID`, `Bytes`, `JSON`, `Uint64` and `Cursor`, the
  directives `@goField` (with `forceResolver`, `name`, `omittable`, `type`,
  `maxList` and `batched`) and `@goModel`, `PageInfo` and `OrderDirection`. Per
  entity: `type X`, its enums, `XConnection` and `XEdge`, `XOrder` and
  `XOrderField` ([order.go:writer.order]), `XWhereInput`
  ([where.go:whereOf]), and `CreateXInput` and `UpdateXInput`
  ([input.go:mutationsOf]). Root Query fields come from
  [graph.go:addQueryField]. `Node`, `node` and `nodes` are emitted under
  `node=on` ([node.go:writeNode], [node.go:rootQuery]).
- [render.go:graph.appScalars] A vocabulary scalar that `apptypes=` lists
  is left out of the written SDL. Only the internal `Check` gets a stub
  `scalar X` for it ([render.go:vocabularyScalars]).

## Invariants
- [graph.go:build] Entities are sorted stably by name, so the output depends
  only on the model. A nil model is an error. `GraphQLGo` with an empty
  `Package` is an error.
- [options.go:checkOptions] An unknown value of a string option is refused.
  An empty value means the default.
- [render.go:render] The written SDL is parsed again and checked with
  `Check` without the application's directives and resolver fields. A
  failure is mapped back to the element that wrote the line
  ([render.go:writer.explain]). Otherwise it is reported as a bug.
- [rules.go:misplaced] An annotation on an element it does not apply to is
  refused. [rules.go:checkSchema] An application directive on a schema is
  refused, and so are type-level annotations on a join entity.
  [rules.go:checkField] holds the per-field refusals, for example
  `OrderField` on json or bytes, and an application directive on an
  implicit foreign key.
- [directive.go:ownDirective] [directive.go:ownDirectives] `@goField` and
  `@goModel` in `graphql.Directives` are refused everywhere, including on
  entities with no GraphQL type. Directive arguments are emitted in sorted
  key order ([directive.go:directives]).
- [names.go:typeNames.add] Two elements declaring one GraphQL type name, a
  builtin name, or a Go name velox-gen reserves are refused.
  [names.go:validName] and [names.go:validEnumValue] check names.
- [fields.go:fill] Two elements mapped to one field name are refused, and so
  is an object with no fields. [fields.go:edgeFieldOf] A negative `MaxList`,
  or `MaxList` on a connection or unique edge, is refused.
- [fields.go:edgeBind] [fields.go:edgeFieldOf] Under gqlgen (`GraphQLGo`
  off) every edge field of every kind gets `@goField(batched: true)`,
  alone or with `name:` and `maxList:`: the marker `gqlgenx.Cost` reads to
  count a generated edge once for its level, as a batch reads it, and a
  field without it once for each row of its parent. Under graphql-go there
  is no marker. The directive declaration in the vocabulary has
  `batched: Boolean` [render.go:vocabulary].
- [surface.go:graph.oneKeyType] Keys of more than one Go type are refused,
  because gqlgen binds every ID to the first model. [surface.go:keyBase] A
  type has an ID only with one primary-key column of an integer, string,
  enum or uuid type.
- [order.go:orderVia] [order.go:orderCount] [order.go:viaCheck] `OrderVia`
  and edge `OrderField` are refused on the wrong edge kind, on edges or
  targets left out of GraphQL, and on guarded or unorderable fields.
- [where.go:resolveOps] `WhereOps` on a type with no predicates is an
  error. `OpsDefault` expands to the type's defaults.
  [where.go:inputFields.add] An input field clashing with `not`, `and` or
  `or`, or with another field, is refused.
- [input.go:mutationsOf] Update needs an ID. Create with a key the caller
  must supply is refused. A create input with no fields is an error.
  [input.go:createDefault] `CreateDefault` is allowed only on a non-nullable
  bool or number field with no `Default`, and its value is range-checked.
- [shared_enum.go:enumShares.claimAs] Fields of one Go enum type that name
  a value differently cannot share one GraphQL enum.
- [split.go:emit.choose] [split.go:checkAppTypes] [split.go:emit.name]
  `entities=` must name schemas with a GraphQL type. `apptypes=` must not
  name a velox-graphql type. Two schemas mapping to one file name are an
  error.
- [graph.go:decode] Annotations are decoded with `UseNumber`, so large
  numbers keep their written form.

## Side Effects
- None outside the process. [check.go:Check] parses in memory.
  [split.go:writer.files] builds `plugin.File` values that the caller
  writes. Warnings are returned in `Surface.Warnings`
  ([options_rules.go:adjust], [input.go:warnUnfilled]) and not printed.

## Verification
- Run: `cd contrib/graphql && go test ./internal/sdl/...` (golden files
  update with `-update`).
