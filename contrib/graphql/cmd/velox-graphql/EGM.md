# velox-graphql (command)

## Overview
The velox-gen plugin executable. velox-gen runs it as
`-plugin velox-graphql[:opt=val,...]`, writes the resolved model to its
stdin as a JSON request, and reads the generated files back from its stdout
as a JSON response. All work is delegated to
[`internal/gqlplugin`](../../internal/gqlplugin/EGM.md).

## Interface
- [main.go:main] Calls `plugin.Main(gqlplugin.Supports, gqlplugin.Generate)`.
- [main.go:package doc] Documents the options: `only=enums`,
  `names=go|schema`, `filters=strict|lenient`, `node=on|off`,
  `idops=equality|kind`, `orderfields=all|annotated`,
  `queryfields=all|annotated`, `optional=nullable|nonnull`,
  `requirededges=nonnull|nullable`, `inputkeys=column|edge`,
  `jsontypes=named|json`, `gqlgenx=linked`, `where=whitelist`,
  `engine=gqlgen|graphql-go`, `sdlfiles=one|entity`, `entities=A+B`,
  `apptypes=A+B`. Parsing lives in `gqlplugin.config`.

## Invariants
- [main.go:package doc] An unknown option fails the run, and `compat=` is
  refused. `gqlplugin.config` enforces both.
- [main.go:package doc] `only=enums` takes no option except `engine`.
- The output is the same as
  [`graphqlgen.Plugin`](../../graphqlgen/EGM.md), byte for byte, because
  both answer through `gqlplugin.Generate`.

## Side Effects
- [main.go:main] Reads stdin and writes stdout through `plugin.Main`. It
  writes no files itself. velox-gen writes the returned files and owns them.
- Under `engine=gqlgen`, without `gqlgenx=linked` or `only=enums`,
  `gqlplugin.Generate` calls `os.Getwd`. `gqlplugin.checkGQLGenConfig`
  reads go.mod from that directory upward. It then reads `.gqlgen.yml`,
  `gqlgen.yml` or `gqlgen.yaml` from the output package's directory up to
  the module root, stopping at the first found. It writes nothing there.

## Verification
- Run: `cd contrib/graphql && go test ./cmd/velox-graphql/...`
