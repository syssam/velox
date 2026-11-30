# graphqlgen

## Overview
Runs velox-graphql in the calling process as a `generate.Plugin`. A program
that uses velox's `generate` package then needs no separate tool build. The
output matches the `velox-graphql` command's, byte for byte.

## Interface
- [graphqlgen.go:Plugin] `Plugin(opts map[string]string) generate.Plugin`
  returns `generate.Plugin{Tool: "velox-graphql", Options: opts, Run: run}`.
  It takes the same options as `-plugin velox-graphql:k=v`.

## Invariants
- [graphqlgen.go:run] The request is JSON-encoded and answered through
  `plugin.Run(gqlplugin.Supports, ..., gqlplugin.Generate)`. It uses the
  same protocol and model checks as the tool, and a panic becomes the
  response's error.
- [graphqlgen.go:run] A response that does not decode returns
  `malformed response: %w`.

## Side Effects
- [graphqlgen.go:run] The request and response go through in-memory
  buffers, with no stdio or network I/O.
- Under `engine=gqlgen`, without `gqlgenx=linked` or `only=enums`,
  `gqlplugin.Generate` calls `os.Getwd`. `gqlplugin.checkGQLGenConfig`
  reads go.mod from that directory upward, then the first gqlgen
  configuration file from the output package's directory up to the module
  root. It writes no files.

## Verification
- Run: `cd contrib/graphql && go test ./graphqlgen/...`
