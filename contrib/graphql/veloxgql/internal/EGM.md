# veloxgql/internal

## Overview
Packages private to the veloxgql runtime and its adapters.

## Subdirectories & Boundaries
- cost: [./cost/EGM.md](./cost/EGM.md) - The operation cost model:
  rows, statements and introspection steps, computed from the document.
- gqlcore: [./gqlcore/EGM.md](./gqlcore/EGM.md) - The batch table, coded
  errors, cursor values and the adapter reader registry that veloxgql and
  gqlgraph share.
