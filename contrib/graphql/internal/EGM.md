# graphql/internal

## Overview
The packages private to the velox-graphql plugin: option handling, SDL and
Go generation, a shared English rule, and test fixtures. `english` is also
imported by the runtime package `veloxgql/gqlgraph`.

## Subdirectories & Boundaries
- gqlplugin: [./gqlplugin/EGM.md](./gqlplugin/EGM.md) - Answers a plugin
  request: parses the options, checks the gqlgen configuration, and returns
  the SDL and Go files.
- sdl: [./sdl/EGM.md](./sdl/EGM.md) - Builds the GraphQL surface of a
  model once, and renders `velox.graphql` from it.
- gogen: [./gogen/EGM.md](./gogen/EGM.md) - Writes the `<label>_gql.go`
  files from the same surface.
- english: [./english/EGM.md](./english/EGM.md) - The indefinite article
  of a name.
- modeltest: [./modeltest/EGM.md](./modeltest/EGM.md) - Embedded
  `plugin.Model` fixtures for tests.
