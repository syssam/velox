package request_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/syssam/velox/contrib/graphql/veloxgql"
	"github.com/syssam/velox/contrib/graphql/veloxgql/gqlgenx/internal/request"
)

// fuzzSDL is the schema FuzzRequestCheck types variables by.
const fuzzSDL = `
type Query { users(first: Int, where: UserWhereInput): [User!]! }
type User { id: ID! name: String! friends: [User!]! }
input UserWhereInput { and: [UserWhereInput!] not: UserWhereInput nameContains: String idIn: [ID!] }
`

// fuzzLimits are limits small enough that the fuzzer reaches each, scaled
// by k.
func fuzzLimits(k int) veloxgql.Limits {
	l := veloxgql.DefaultLimits()
	l.MaxTokens, l.MaxFields, l.MaxFragments, l.MaxDepth = 120*k, 24*k, 4*k, 6*k
	l.MaxNameBytes, l.MaxLiteralBytes, l.MaxVariableNodes, l.MaxBodyBytes = 12*k, 24*k, 40*k, 1500*k
	return l
}

// FuzzRequestCheck: Check never panics; it refuses a request with a parse
// error or ErrRequestTooLarge, and with a message; it decides the same each
// time; and what it lets through under small limits it lets through under
// limits twice as large.
func FuzzRequestCheck(f *testing.F) {
	for _, c := range [][3]string{
		{"", `{ users(first: 2) { id name } }`, ``},
		{"Q", `query Q($w: UserWhereInput) { users(where: $w) { id friends { id friends { name } } } }`, `{"w":{"and":[{"nameContains":"ab"},{"not":{"idIn":["1","2"]}}]}}`},
		{"", `{ a: users { id } a: users { name } ...F ...F } fragment F on Query { users { id } }`, ``},
		{"", `{ users { ...A } } fragment A on User { ...B } fragment B on User { ...A }`, ``},
		{"", `{ users(where: {and: [{and: [{and: [{nameContains: "x"}]}]}]}) { id } }`, ``},
		{"", `{ users { id } } query Q { __typename }`, `{"x":[[[[[[[1]]]]]]]}`},
		{"", "{ users(first: 1) { id @skip(if: true) name @include(if: $v) } }", `{"v":true}`},
		{"", `{ users { "unterminated } }`, ``},
		{"", ``, `{"w":{"nameContains":"` + string(bytes.Repeat([]byte("x"), 200)) + `"}}`},
		{"averyveryverylongoperationname", `query averyveryverylongoperationname { users { id } }`, `null`},
	} {
		f.Add(c[0], c[1], c[2])
	}
	schema := gqlparser.MustLoadSchema(&ast.Source{Input: fuzzSDL})
	tight, loose := request.NewBounds(fuzzLimits(1), schema), request.NewBounds(fuzzLimits(2), schema)
	f.Fuzz(func(t *testing.T, name, query, vars string) {
		var vs map[string]any
		dec := json.NewDecoder(bytes.NewReader([]byte(vars)))
		dec.UseNumber() // as gqlgen decodes them
		if dec.Decode(&vs) != nil {
			vs = nil
		}
		err := request.Check(name, query, vs, tight)
		if err != nil {
			if err.Message == "" {
				t.Fatalf("a refusal with no message: %#v", err)
			}
			if code, _ := err.Extensions["code"].(string); code != "GRAPHQL_PARSE_FAILED" && !errors.Is(err, veloxgql.ErrRequestTooLarge) {
				t.Fatalf("refused with %v, neither a parse error nor ErrRequestTooLarge", err)
			}
		}
		if again := request.Check(name, query, vs, tight); (again == nil) != (err == nil) {
			t.Fatalf("Check decided %v, then %v", err, again)
		}
		if err == nil {
			if l := request.Check(name, query, vs, loose); l != nil {
				t.Fatalf("passed under the limits, refused under twice them: %v", l)
			}
		}
	})
}
