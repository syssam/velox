# internal/repocheck

## Overview
Repository-level tests, not one package's. They cover godoc rules, the
README quick start, the root's generated handles and generic methods, the
lint configs, CI and its local mirror agreeing, fuzz targets, the public-API
snapshot and compile cost. They also check that the agent guide
`docs/for-agents.md` names only real root errors, the API's shape at compile
time (Save names a column, group keys, Values, typed hook accessors), and the
grouping `scripts/ci-changes.sh` derives, and that the EGM.md contracts
cite code, versions and contracts that exist. Its only non-test file is the
package doc.

## Interface
- None exported. The package doc is the only non-test code [doc.go:package repocheck].

## Invariants
- None in non-test code. The invariants live in the tests: `TestPublicAPISnapshot` against `testdata/api.txt`, `TestCILocalMirrorsCI`, `TestCIComposeImagesMatchCI`, `TestReadmeQuickStart`, `TestHandlesFileIsCurrent`, `TestForAgentsDoc`, `TestCIChangesGroups` [api_test.go:TestPublicAPISnapshot] [ci_test.go:TestCILocalMirrorsCI] [ci_test.go:TestCIComposeImagesMatchCI] [readme_test.go:TestReadmeQuickStart] [handles_test.go:TestHandlesFileIsCurrent] [foragents_test.go:TestForAgentsDoc] [cichanges_test.go:TestCIChangesGroups].
- `TestCIComposeImagesMatchCI` requires every pinned `postgres` and `mysql` image (tag and sha256 digest) of `scripts/docker-compose.ci.yml` to be one `ci.yml` pins, and a pinned image of each service to exist; it checks that a changed digest, a changed tag and a missing pin are each reported.
- `TestEGMCitations` requires every citation (a Go file and a name, in brackets) in an EGM.md to name a file, relative to the EGM.md or the repository's root, and a declaration in it or its package; `TestEGMVersions` requires every `GeneratedCodeIsVersionN` an EGM.md names to be the declared one, veloxgql's under `contrib/graphql`; `TestEGMConstValues` requires a number given beside a cited constant to be its value; `TestEGMLinks` requires every linked EGM.md to exist [egm_test.go:TestEGMCitations] [egm_test.go:TestEGMVersions] [egm_test.go:TestEGMConstValues] [egm_test.go:TestEGMLinks].
- `TestFailuresPrintWant` requires a test failure whose condition compares with a want… value to print it; `TestFailuresWithoutWant` checks its detector [failmsg_test.go:TestFailuresPrintWant].
- The compile-time API-shape tests are `TestSaveNamesAColumnAtCompileTime`, `TestGroupKeyAtCompileTime`, `TestValuesAtCompileTime` and `TestTypedHookAccessorsAtCompileTime` [save_compile_test.go:TestSaveNamesAColumnAtCompileTime] [save_compile_test.go:TestTypedHookAccessorsAtCompileTime].

## Side Effects
- None in non-test code.

## Verification
- Run: `go test ./internal/repocheck/...` (API snapshot: `-run TestPublicAPISnapshot -update-api`)
