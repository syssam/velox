# veloxvet/cmd

## Overview
Holds the command that drives the `veloxvet` analyzers.

## Subdirectories & Boundaries
- veloxvet: [`./veloxvet/EGM.md`](./veloxvet/EGM.md) - `multichecker` driver
  running every analyzer in `veloxvet.Analyzers`, as a `go vet -vettool` or
  standalone.
