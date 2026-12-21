# plugin

## Overview
Package `plugin` defines the JSON-over-stdin/stdout protocol between velox-gen
and a generator plugin run as `go tool <name>` (for example
`velox-graphql`), plus `Main`/`Run` helpers that decode and check a request and
encode the response. It also holds velox-gen's frozen, ent-compatible naming
helpers. It imports only the standard library.

## Interface
- `[plugin.go:ProtocolVersion]` = 2 and `[plugin.go:ModelVersion]` = 3.
- `[plugin.go:Request]` (`plugin_protocol`, `generator`, `out_package`,
  `out_path`, `options`, `model`) and `[plugin.go:Response]`
  (`plugin_protocol`, `files`, `warnings`, `error`).
- `[plugin.go:File]` (`path`, `content` without the generated header).
- Model types: `[plugin.go:Model]`, `[plugin.go:Entity]`,
  `[plugin.go:Field]`, `[plugin.go:Edge]`, `[plugin.go:Index]`,
  `[plugin.go:Enum]`, `[plugin.go:Check]`; `[plugin.go:EdgeKind]` with
  `O2O`, `O2M`, `M2O`, `M2M`.
- `[main.go:Supports]`, `[main.go:GenerateFunc]`,
  `[main.go:Run]` `Run(s Supports, in io.Reader, out io.Writer,
  gen GenerateFunc) error`, `[main.go:Main]`.
- Naming: `[names.go:Snake]`, `[names.go:GoName]`, `[names.go:Plural]`,
  `[names.go:Singular]`, `[names.go:GoPlural]`.

## Invariants
- `Run` answers with an `Error` response and does not call `gen` when the
  plugin's `Supports` differs from the built-in versions, the request cannot be
  decoded, its protocol differs, its model is nil, or the model version
  differs (`[main.go:answer]`).
- A malformed model is refused as "the model is malformed: ..." (dangling
  edge targets, refs, join entities, fields, primary-key indexes; Join,
  Through or Unfilled on a non-M2M edge; and similar)
  (`[main.go:Model.check]`, `[main.go:Edge.check]`,
  `[main.go:Edge.checkThrough]`).
- Every response carries `Protocol = ProtocolVersion`; when `gen` errors, the
  files are dropped and the error and warnings are kept (`[main.go:Run]`,
  `[main.go:answer]`).
- A panic in `gen` becomes "the plugin panicked: <value>"; the stack is
  appended only with `VELOX_PLUGIN_TRACE=1` (`[main.go:call]`).
- `Run` returns an error only when the response cannot be encoded
  (`[main.go:Run]`).
- File path rules (relative slash path, `.go`/`.graphql`/`.proto`, no hidden,
  `testdata` or `vendor` directories, no collisions) are enforced by
  velox-gen, not here (the package doc's "The response" [doc.go:package doc]).
- The naming helpers are frozen within a major version; `Plural` and
  `Singular` replay go-openapi/inflect v0.19.0's default rules, pinned by
  golden tables (the package doc's "Naming" [doc.go:package doc], [inflect.go:newRuleset]).

## Side Effects
- `Main` reads `os.Stdin`, writes `os.Stdout`, and on failure prints
  "<prog>: <err>" to stderr and exits 1 (`[main.go:Main]`).
- Reads the env var `VELOX_PLUGIN_TRACE` (`[main.go:call]`).
- The inflection rule set is built once, lazily (`[inflect.go:defaultRules]`).

## Verification
- Run: `go test ./plugin/...` (from the repo root)
