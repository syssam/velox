// This module pins gqlc, graphql-go's code generator, for TestGqlcBinds,
// which builds an application with gqlc as a tool, offline. gqlc is in the
// graphql-go/codegen module, which contrib/graphql does not require: a
// requirement there would put codegen and x/tools in the module graph of
// every program that uses contrib/graphql. It is never published. The test
// fails when its graphql-go is not the one contrib/graphql requires.
module github.com/syssam/velox/contrib/graphql/cmd/velox-graphql/testdata/gqlc

go 1.27.0

toolchain go1.27.5

tool github.com/syssam/graphql-go/codegen/cmd/gqlc

require (
	github.com/agnivade/levenshtein v1.2.2 // indirect
	github.com/kr/text v0.2.0 // indirect
	github.com/syssam/graphql-go v1.0.0 // indirect
	github.com/syssam/graphql-go/codegen v1.0.0 // indirect
	github.com/vektah/gqlparser/v2 v2.5.64 // indirect
	golang.org/x/mod v0.42.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/tools v0.52.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)
