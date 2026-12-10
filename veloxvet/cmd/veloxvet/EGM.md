# veloxvet (command)

## Overview
The `veloxvet` command runs every analyzer in `veloxvet.Analyzers` through
`golang.org/x/tools/go/analysis/multichecker`. Use it as
`go vet -vettool=$(which veloxvet) ./...` or as `veloxvet ./...`.

## Interface
- `[main.go:main]` `multichecker.Main(veloxvet.Analyzers...)`; it defines no
  flags of its own.
- Flags come from multichecker: per-analyzer selectors (`-unbounded`,
  `-zerodefault`, `-handles`, `-locktx`) and `-locktx.enable` from
  `[../../locktx.go:init]`.

## Invariants
- It always registers exactly `veloxvet.Analyzers`; naming one analyzer flag
  runs only the analyzers named, and LockTx still needs `-locktx.enable`
  (`[main.go:main]`, `[../../doc.go:package doc]`).

## Side Effects
- `multichecker.Main` parses `os.Args`, loads packages, prints diagnostics
  and calls `os.Exit` (`[main.go:main]`).

## Verification
- Run: `go test ./...` from `veloxvet/` (own module)
