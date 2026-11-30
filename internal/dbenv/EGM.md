# internal/dbenv

## Overview
Reads the test database variables `VELOX_TEST_POSTGRES`, `VELOX_TEST_MYSQL`
and `VELOX_TEST_MYSQL_ADMIN` for integration tests across the repo.

## Interface
- `T` is the subset of `testing.TB` it uses (`Helper`, `Fatalf`, `Skipf`) [dbenv.go:T].
- `Need(t, name)` returns the value, or skips/fails the test when it is unset [dbenv.go:Need].
- `Optional(t, name)` returns the value or "" [dbenv.go:Optional].
- `Required = "VELOX_ITEST_REQUIRE"` [dbenv.go:Required].

## Invariants
- With `VELOX_ITEST_REQUIRE=1`, as CI and `scripts/ci-local.sh` set it, an unset variable fails the test in both `Need` and `Optional` [dbenv.go:Need] [dbenv.go:Optional].

## Side Effects
- Reads environment variables [dbenv.go:Need].

## Verification
- Run: `go test ./internal/dbenv/...`
