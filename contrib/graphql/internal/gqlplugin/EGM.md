# gqlplugin

## Overview
velox-graphql's answer to a plugin request. The
[command](../../cmd/velox-graphql/EGM.md) and
[`graphqlgen`](../../graphqlgen/EGM.md) share it. It turns the options into
an `sdl.Config`, checks that a gqlgen configuration binds `gqlgenx` when
needed, and returns the SDL files from [`sdl`](../sdl/EGM.md), the Go files
from [`gogen`](../gogen/EGM.md), and the warnings.

## Interface
- [gqlplugin.go:Supports] `plugin.Supports{Protocol: 2, Model: 3}`.
- [gqlplugin.go:Generate] `Generate(req *plugin.Request) ([]plugin.File,
  []string, error)`. It returns the SDL files from `sdl.RenderFiles`, the Go
  files from `gogen.RenderSurface`, and the Surface's warnings. Under
  `only=enums` it returns `gogen.RenderEnums` files and no warnings.
- [gqlplugin.go:config] Turns `req.Options` into an `sdl.Config`. It takes
  `only=enums`, `where=whitelist`, `engine=gqlgen|graphql-go`,
  `gqlgenx=linked`, `sdlfiles=one|entity`, `entities=A+B`, `apptypes=A+B`, and
  every key `sdl.Config.SetOption` accepts.
- [gqlgencheck.go:checkGQLGenConfig] Checks that the gqlgen configuration
  binds `gqlgenx`.

## Invariants
- [gqlplugin.go:config] `compat=` is always refused with the `compatGone`
  text.
- [gqlplugin.go:config] An unknown option, or an empty value for a
  `SetOption` key, is refused with `sdl.OptionHelp()` in the error.
- [gqlplugin.go:config] `entities=` and `apptypes=` split on `+`. An empty
  or repeated name is an error.
- [gqlplugin.go:config] `node` and `engine=graphql-go` set `cfg.Package` to
  `req.OutPath`. `engine=graphql-go` also sets `cfg.GraphQLGo`.
- [gqlplugin.go:Generate] Under `only=enums`, any option except `only` and
  `engine` is refused.
- [gqlplugin.go:Generate] The gqlgen configuration check runs after
  rendering, only when the engine is not graphql-go and `gqlgenx=linked` is
  not set.
- [gqlgencheck.go:checkGQLGenConfig] It refuses when no module holds
  `OutPath`, or when no gqlgen configuration exists between the package's
  directory and its module root.
- [gqlgencheck.go:packageModule] The package's module is the one whose path
  is the longest prefix of `OutPath`, among the module holding the working
  directory and the modules its go.work uses.
- [gqlgencheck.go:workspaceModules] The go.work is the one `GOWORK` names,
  else the nearest at or above the directory. `GOWORK=off` uses none.
- [gqlgencheck.go:gqlgenConfigs] It looks for `.gqlgen.yml`, `gqlgen.yml`
  and `gqlgen.yaml`, starting in the generated package's directory and going
  up to the module root. The first file found decides.
- [gqlgencheck.go:bindsGQLGenx] `#` comments are ignored. The gqlgenx
  import path counts only when it is not the start of a longer path.

## Side Effects
- [gqlplugin.go:Generate] Calls `os.Getwd` to find where to start looking
  for the module.
- [gqlgencheck.go:checkGQLGenConfig] [gqlgencheck.go:packageModule] Read the
  gqlgen configuration files, go.mod files and go.work with `os.ReadFile`.
- Writes no files. The `plugin.File` values and warnings go back to the
  caller.

## Verification
- Run: `cd contrib/graphql && go test ./internal/gqlplugin/...`
