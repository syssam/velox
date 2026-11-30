package cost_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/validator"
	_ "modernc.org/sqlite"

	"github.com/syssam/velox"
	"github.com/syssam/velox/contrib/graphql/veloxgql"
	"github.com/syssam/velox/contrib/graphql/veloxgql/gqlgenx"
)

// stmt is what a field that runs a statement adds.
const stmt = 100

// saturated is the most Cost returns: 1<<62, clamped to the platform's int.
var saturated = int(min(int64(1)<<62, int64(math.MaxInt)))

// costSDL is a schema of connections, a list and an interface.
const costSDL = `
directive @goField(forceResolver: Boolean, name: String, maxList: Int, batched: Boolean) on FIELD_DEFINITION
interface Node { id: ID! }
type PageInfo { hasNextPage: Boolean! endCursor: String }
type Query {
	users(first: Int, last: Int): UserConnection!
	node(id: ID!): Node
	nodes(ids: [ID!]!): [Node]!
}
type User implements Node {
	id: ID!
	name: String!
	tags: [String!]!
	friends: [User!]! @goField(batched: true)
	posts(first: Int, last: Int): PostConnection! @goField(batched: true)
	profile: User
	recent: [Post!]!
	feed(first: Int): PostConnection!
}
type Post implements Node {
	id: ID!
	title: String!
	author: User! @goField(batched: true)
	preview: Post @goField(forceResolver: true)
}
type UserConnection { edges: [UserEdge!]! pageInfo: PageInfo! totalCount: Int! }
type UserEdge { node: User! cursor: String! }
type PostConnection { edges: [PostEdge!]! pageInfo: PageInfo! totalCount: Int! }
type PostEdge { node: Post! cursor: String! }
`

// costOf parses and validates query, and returns its Cost under l.
func costOf(t *testing.T, query string, vars map[string]any, l veloxgql.Limits) int {
	t.Helper()
	schema := gqlparser.MustLoadSchema(&ast.Source{Input: costSDL})
	doc, errs := gqlparser.LoadQueryWithRules(schema, query, nil)
	if len(errs) > 0 {
		t.Fatalf("%s: %v", query, errs)
	}
	op := doc.Operations[0]
	if vars != nil {
		var err error
		if vars, err = validator.VariableValues(schema, op, vars); err != nil {
			t.Fatal(err)
		}
	}
	return gqlgenx.Cost(schema, op, vars, l)
}

// TestCostAppResolvedPerRow: a field of an object type without
// @goField(batched: true), which the application resolves, sends its
// statement once for each value of its parent, and each statement below it
// runs for each value it returns, as no batch holds them. A generated edge's
// statement runs once for its level.
func TestCostAppResolvedPerRow(t *testing.T) {
	l := veloxgql.DefaultLimits()
	l.MaxList = 4
	for _, c := range []struct {
		name  string
		query string
		want  int
	}{
		// users, then profile for each of 3 users. Rows: users, edges, and 3
		// of node, profile and name.
		{"object", `{ users(first: 3) { edges { node { profile { name } } } } }`, stmt + 3*stmt + 1 + 1 + 3*3},
		// profile, its posts and their totalCount for each user.
		{"below an app field", `{ users(first: 3) { edges { node { profile { posts(first: 2) { totalCount } } } } } }`,
			stmt + 3*3*stmt + 1 + 1 + 3*(1+1+1+1)},
		// recent for each user, and author for each of its MaxList posts.
		{"list", `{ users(first: 3) { edges { node { recent { author { name } } } } } }`,
			stmt + 3*(stmt+4*stmt) + 1 + 1 + 3*(1+1+4*2)},
		// An app connection's totalCount runs for each user too.
		{"connection", `{ users(first: 3) { edges { node { feed(first: 2) { totalCount } } } } }`,
			stmt + 3*2*stmt + 1 + 1 + 3*(1+1+1)},
		// A generated edge below a generated edge: one statement a level.
		{"batched", `{ users(first: 3) { edges { node { friends { name } } } } }`,
			2*stmt + 1 + 1 + 3*(1+1+4)},
	} {
		if got := costOf(t, c.query, nil, l); got != c.want {
			t.Errorf("%s: cost %d, want %d", c.name, got, c.want)
		}
	}

	// The review's query: 100 users, 100 posts each, and an app-resolved
	// preview of each post, 10000 statements, over the default MaxCost.
	l = veloxgql.DefaultLimits()
	q := `{ users(first: 100) { edges { node { posts(first: 100) { edges { node { preview { id } } } } } } } }`
	if got := costOf(t, q, nil, l); got < 100*100*stmt || got <= l.MaxCost {
		t.Errorf("10000 previews cost %d, want at least %d and over MaxCost %d", got, 100*100*stmt, l.MaxCost)
	}
}

func TestCostConnections(t *testing.T) {
	l := veloxgql.DefaultLimits()
	l.MaxPage = 7
	for _, c := range []struct {
		name  string
		query string
		want  int
	}{
		// The field, its edges, and a page of node and name, and a statement.
		{"first", `{ users(first: 10) { edges { node { name } } } }`, stmt + 1 + 1 + 10*(1+1)},
		{"neither first nor last is MaxPage", `{ users { edges { node { name } } } }`, stmt + 1 + 1 + 7*2},
		{"last", `{ users(last: 5) { edges { node { name } } } }`, stmt + 1 + 1 + 5*2},
		// A nested connection's statement takes no multiplier: a batch reads it
		// once. Its totalCount is a statement of its own.
		{"nested", `{ users(first: 10) { edges { node { posts(first: 2) { totalCount } } } } }`, 3*stmt + 1 + 1 + 10*(1+1+1)},
		// A connection's totalCount and pageInfo are read once, whatever first is.
		{"totalCount and pageInfo", `{ users(first: 4) { totalCount pageInfo { hasNextPage } } }`, 2*stmt + 1 + 1 + 2},
		{"first 0", `{ users(first: 0) { edges { node { name } } } }`, stmt + 1 + 1},
		{"first 0, totalCount", `{ users(first: 0) { totalCount } }`, 2*stmt + 1 + 1},
	} {
		if got := costOf(t, c.query, nil, l); got != c.want {
			t.Errorf("%s: cost %d, want %d", c.name, got, c.want)
		}
	}
}

func TestCostVariables(t *testing.T) {
	l := veloxgql.DefaultLimits()
	const q = `query ($n: Int) { users(first: $n) { edges { node { name } } } }`
	const base = stmt + 1 + 1
	if got, want := costOf(t, q, map[string]any{"n": 7}, l), base+7*2; got != want {
		t.Errorf("first: $n = 7: cost %d, want %d", got, want)
	}
	if got, want := costOf(t, q, map[string]any{"n": float64(7)}, l), base+7*2; got != want {
		t.Errorf("first: $n = 7.0 (JSON): cost %d, want %d", got, want)
	}
	if got, want := costOf(t, q, nil, l), base+100*2; got != want {
		t.Errorf("first: $n unset: cost %d, want MaxPage's %d", got, want)
	}
	const d = `query ($n: Int = 3) { users(first: $n) { edges { node { name } } } }`
	if got, want := costOf(t, d, nil, l), base+3*2; got != want {
		t.Errorf("first: $n with default 3: cost %d, want %d", got, want)
	}
}

// TestCostDodges: the ways a client might make a request look cheaper than it
// is are each counted (Review Focus 4).
func TestCostDodges(t *testing.T) {
	l := veloxgql.DefaultLimits()
	const one = `users(first: 10) { edges { node { name } } }`
	single := costOf(t, `{ `+one+` }`, nil, l)

	// Aliases.
	var aliases strings.Builder
	for i := range 50 {
		fmt.Fprintf(&aliases, "a%d: %s ", i, one)
	}
	if got := costOf(t, `{ `+aliases.String()+` }`, nil, l); got != 50*single {
		t.Errorf("50 aliases: cost %d, want %d", got, 50*single)
	}

	// A fragment spread at 30 places costs 30 times the fragment.
	var spreads strings.Builder
	for i := range 30 {
		fmt.Fprintf(&spreads, "a%d: users(first: 1) { edges { node { ...F } } } ", i)
	}
	frag := `fragment F on User { name posts(first: 10) { totalCount } }`
	// users(first: 1) { edges { node { name posts { totalCount } } } }: three
	// statements, and the rows of one page.
	perSpread := 3*stmt + 1 + 1 + 1*(1+(1+1+1))
	if got := costOf(t, `{ `+spreads.String()+` } `+frag, nil, l); got != 30*perSpread {
		t.Errorf("30 spreads: cost %d, want %d", got, 30*perSpread)
	}

	// A fragment DAG: each fragment spreads the next twice, so costing every
	// spread again would take 2^40 steps. Each is costed once.
	var dag strings.Builder
	for i := range 40 {
		fmt.Fprintf(&dag, "fragment F%d on User { name ...F%d ...F%d } ", i, i+1, i+1)
	}
	dag.WriteString(`fragment F40 on User { name }`)
	got := costOf(t, `{ users(first: 1) { edges { node { ...F0 } } } } `+dag.String(), nil, l)
	// The cost is over 2^41, so on a platform whose int is 32 bits it is
	// clamped to math.MaxInt.
	if want := int(min(stmt+1+1+1*(1+(int64(1)<<41-1)), int64(math.MaxInt))); got != want {
		t.Errorf("fragment DAG: cost %d, want %d", got, want)
	}

	// Huge first at five levels saturates, and does not wrap.
	const huge = 1000000
	deep := fmt.Sprintf(`{ users(first: %[1]d) { edges { node { posts(first: %[1]d) { edges { node { author { posts(first: %[1]d) { edges { node { author { posts(first: %[1]d) { edges { node { author { posts(first: %[1]d) { totalCount } } } } } } } } } } } } } } } } }`, huge)
	if got := costOf(t, deep, nil, l); got != saturated {
		t.Errorf("five levels of first: %d: cost %d, want %d", huge, got, saturated)
	}
	if got, want := costOf(t, `query ($n: Int) { users(first: $n) { edges { node { name } } } }`, map[string]any{"n": 1 << 30}, l), stmt+1+1+(1<<30)*2; got != want {
		t.Errorf("first: 1<<30: cost %d, want %d", got, want)
	}

	// Inline fragments on node: every branch counts.
	const node = `{ node(id: "x") { ... on User { posts { totalCount } } ... on Post { title } } }`
	if got, want := costOf(t, node, nil, l), 4*stmt+1+(1+1)+1; got != want {
		t.Errorf("node with two branches: cost %d, want %d", got, want)
	}
	// A selection that @skip leaves out costs nothing.
	if got, want := costOf(t, `{ users(first: 2) @skip(if: true) { totalCount } }`, nil, l), 0; got != want {
		t.Errorf("@skip: cost %d, want %d", got, want)
	}
}

// TestCostSkipInclude: a selection that @skip(if: true) or @include(if: false)
// leaves out costs nothing, its condition a literal or a variable's value, or
// a missing variable's default. One whose condition is not a boolean counts,
// as an upper bound.
func TestCostSkipInclude(t *testing.T) {
	l := veloxgql.DefaultLimits()
	l.MaxPage = 7
	const withVar = `query ($s: Boolean!) { users(first: 2) @skip(if: $s) { totalCount } }`
	const one = 2*stmt + 1 + 1 // a connection with its totalCount
	for _, c := range []struct {
		name  string
		query string
		vars  map[string]any
		want  int
	}{
		{"skip true", `{ users(first: 2) @skip(if: true) { totalCount } }`, nil, 0},
		{"include false", `{ users(first: 2) @include(if: false) { totalCount } }`, nil, 0},
		{"skip false", `{ users(first: 2) @skip(if: false) { totalCount } }`, nil, one},
		{"include true", `{ users(first: 2) @include(if: true) { totalCount } }`, nil, one},
		{"skip by variable, true", withVar, map[string]any{"s": true}, 0},
		{"skip by variable, false", withVar, map[string]any{"s": false}, one},
		{"skip by variable, missing", withVar, nil, one},
		{"include by variable, false", `query ($i: Boolean!) { users(first: 2) @include(if: $i) { totalCount } }`, map[string]any{"i": false}, 0},
		{"inline fragment", `{ users(first: 2) { totalCount } ... @include(if: false) { node(id: "x") { id } } }`, nil, one},
		{"fragment spread", `{ ...F @skip(if: true) users(first: 1) { totalCount } } fragment F on Query { many: users(first: 5) { totalCount } }`, nil, one},
		{"spread skipped once, taken once", `{ ...F @skip(if: true) other: users(first: 1) { totalCount } ...F } fragment F on Query { many: users(first: 5) { totalCount } }`, nil, one + one},
		{"skipped child", `{ users(first: 2) { totalCount edges @skip(if: true) { node { name } } } }`, nil, one},
		// Both on one selection: either one leaves it out.
		{"skip true, include true", `{ users(first: 2) @skip(if: true) @include(if: true) { totalCount } }`, nil, 0},
		{"skip false, include false", `{ users(first: 2) @skip(if: false) @include(if: false) { totalCount } }`, nil, 0},
		{"skip false, include true", `{ users(first: 2) @skip(if: false) @include(if: true) { totalCount } }`, nil, one},
		{"skip true by variable, include true", `query ($s: Boolean!) { users(first: 2) @include(if: true) @skip(if: $s) { totalCount } }`, map[string]any{"s": true}, 0},
		// A missing variable reads its default.
		{"skip by a missing variable's default", `query ($s: Boolean = true) { users(first: 2) @skip(if: $s) { totalCount } }`, nil, 0},
	} {
		if got := costOf(t, c.query, c.vars, l); got != c.want {
			t.Errorf("%s: cost %d, want %d", c.name, got, c.want)
		}
	}
	// A variable of the wrong type, or null, which gqlgen's coercion would
	// refuse for a Boolean!, does not skip when Cost is handed it as it is.
	schema := gqlparser.MustLoadSchema(&ast.Source{Input: costSDL})
	doc, errs := gqlparser.LoadQueryWithRules(schema, withVar, nil)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	for name, v := range map[string]any{"a string": "yes", "null": nil} {
		if got := gqlgenx.Cost(schema, doc.Operations[0], map[string]any{"s": v}, l); got != one {
			t.Errorf("skip by %s variable: cost %d, want %d", name, got, one)
		}
	}
}

// TestCostSkipStillReads: a directive leaves a field out of the response, not the
// rows of the field above it, which are read anyway.
func TestCostSkipStillReads(t *testing.T) {
	l := veloxgql.DefaultLimits()
	for _, c := range []struct{ name, kept, skipped string }{
		{"edges", `{ users(first: 100) { edges { __typename } } }`, `{ users(first: 100) { edges { cursor @skip(if: true) } } }`},
		{"node", `{ users(first: 100) { edges { node { __typename } } } }`, `{ users(first: 100) { edges { node { name @include(if: false) } } } }`},
		{"list", `{ users(first: 100) { edges { node { friends { __typename } } } } }`, `{ users(first: 100) { edges { node { friends { id @skip(if: true) } } } } }`},
		{"variable", `{ users(first: 100) { edges { __typename } } }`, `query ($s: Boolean = true) { users(first: 100) { edges { cursor @skip(if: $s) } } }`},
		{"inline fragment", `{ users(first: 100) { edges { __typename } } }`, `{ users(first: 100) { edges { ... @skip(if: true) { cursor } } } }`},
		{"spread", `{ users(first: 100) { edges { __typename } } }`, `{ users(first: 100) { edges { ...E @skip(if: true) } } } fragment E on UserEdge { cursor }`},
		{"nested", `{ users(first: 100) { edges { node { posts(first: 100) { edges { __typename } } } } } }`, `{ users(first: 100) { edges { node { posts(first: 100) { edges { cursor @skip(if: true) } } } } } }`},
		{"first level", `{ __schema { types { __typename } } }`, `{ __schema { types { name @skip(if: true) } } }`},
	} {
		kept, skipped := costOf(t, c.kept, nil, l), costOf(t, c.skipped, nil, l)
		if skipped != kept {
			t.Errorf("%s: cost %d with the leaf skipped, and %d with it kept", c.name, skipped, kept)
		}
	}
}

// TestCostMutationWrites: what a mutation's input sends counts, read from a
// literal or a variable.
func TestCostMutationWrites(t *testing.T) {
	schema := gqlparser.MustLoadSchema(&ast.Source{Input: `
input PostInput { title: String clearTitle: Boolean authorID: ID tagIDs: [ID!] addTagIDs: [ID!] removeTagIDs: [ID!] clearTags: Boolean }
type Post { id: ID! }
type Query { post: Post }
type Mutation { create(input: PostInput!): Post! createMany(input: [PostInput!]!): [Post!]! ping(id: ID): Post! }
`})
	l := veloxgql.DefaultLimits()
	base := func(query string, vars map[string]any) int {
		t.Helper()
		doc, errs := gqlparser.LoadQueryWithRules(schema, query, nil)
		if len(errs) > 0 {
			t.Fatalf("%s: %v", query, errs)
		}
		return gqlgenx.Cost(schema, doc.Operations[0], vars, l)
	}
	// The field and id, its size, its statement, and the writes.
	cost := func(size, statements int) int { return 2 + size + 100*(1+statements) }
	for _, c := range []struct {
		name, input string
		size        int
		statements  int
	}{
		{"a column", `{ title: "x" }`, 2, 2},
		{"clear a column", `{ clearTitle: true }`, 2, 2},
		{"clear false", `{ clearTags: false }`, 2, 2},
		{"clear an edge", `{ clearTags: true }`, 2, 5},
		{"add", `{ addTagIDs: ["1"] }`, 2, 4},
		{"add none", `{ addTagIDs: [] }`, 1, 2},
		{"remove", `{ removeTagIDs: ["1", "2"] }`, 3, 4},
		{"an edge's IDs", `{ tagIDs: ["1"] }`, 2, 4},
		{"an edge's ID", `{ authorID: "1" }`, 2, 7},
		{"null ID", `{ authorID: null }`, 2, 2},
		{"all", `{ title: "x", clearTags: true, addTagIDs: ["1"], removeTagIDs: ["2"] }`, 5, 9},
	} {
		if got, want := base(`mutation { create(input: `+c.input+`) { id } }`, nil), cost(c.size, c.statements); got != want {
			t.Errorf("%s: cost %d, want %d", c.name, got, want)
		}
	}
	const byVar = `mutation ($i: PostInput!) { create(input: $i) { id } }`
	if got, want := base(byVar, map[string]any{"i": map[string]any{"clearTags": true, "addTagIDs": []any{"1"}}}), cost(3, 7); got != want {
		t.Errorf("by a variable: cost %d, want %d", got, want)
	}
	// A list of inputs writes each: two rows, the second clearing an edge. The
	// field returns a list, of up to MaxList ids.
	ids := 1 + l.MaxList
	const many = `mutation { createMany(input: [{ title: "x" }, { clearTags: true }]) { id } }`
	if got, want := base(many, nil), ids+(2+2)+100*(1+2+5); got != want {
		t.Errorf("a list of inputs: cost %d, want %d", got, want)
	}
	const manyVar = `mutation ($i: [PostInput!]!) { createMany(input: $i) { id } }`
	if got, want := base(manyVar, map[string]any{"i": []any{map[string]any{}, map[string]any{}, map[string]any{}}}), ids+3+100*(1+3*2); got != want {
		t.Errorf("a list of inputs by a variable: cost %d, want %d", got, want)
	}
	if got, want := base(`mutation { ping(id: "1") { id } }`, nil), 2+100; got != want {
		t.Errorf("no input object: cost %d, want %d", got, want)
	}
	if got, want := base(`mutation { a: create(input: { clearTags: true }) { id } b: create(input: { clearTags: true }) { id } }`, nil), 2*cost(2, 5); got != want {
		t.Errorf("twice: cost %d, want %d", got, want)
	}
}

func TestCostNodesAndLists(t *testing.T) {
	l := veloxgql.DefaultLimits()
	l.MaxList = 20
	for _, c := range []struct {
		name  string
		query string
		vars  map[string]any
		want  int
	}{
		// nodes(ids:) reads each of its IDs, with a statement for each type of
		// Node (User and Post), however many IDs it has.
		{"nodes", `{ nodes(ids: ["a", "b", "c"]) { id } }`, nil, 2*stmt + 1 + 3*1},
		{"nodes of one ID", `{ nodes(ids: "a") { id } }`, nil, 2*stmt + 1 + 1*1},
		{"nodes by a variable", `query ($ids: [ID!]!) { nodes(ids: $ids) { id } }`, map[string]any{"ids": manyIDs(50000)}, 2*stmt + 1 + 50000*1},
		{"nodes with an edge", `{ nodes(ids: ["a", "b"]) { ... on Post { author { name } } } }`, nil, 3*stmt + 1 + 2*(1+1)},
		{"a list of objects", `{ users(first: 1) { edges { node { friends { name } } } } }`, nil, 2*stmt + 1 + 1 + 1*(1+(1+20*1))},
		{"a to-one object", `{ node(id: "x") { ... on Post { author { name } } } }`, nil, 3*stmt + 1 + (1 + 1)},
		{"a list of scalars", `{ users(first: 1) { edges { node { tags } } } }`, nil, stmt + 1 + 1 + 1*(1+1)},
		{"__typename", `{ __typename }`, nil, 1},
	} {
		if got := costOf(t, c.query, c.vars, l); got != c.want {
			t.Errorf("%s: cost %d, want %d", c.name, got, c.want)
		}
	}
}

// manyIDs is n IDs, as a variable's value.
func manyIDs(n int) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = fmt.Sprint(i)
	}
	return out
}

// costListSDL is a schema of list edges, as velox-graphql writes them: one with
// graphql.MaxList, one without.
const costListSDL = `
directive @goField(forceResolver: Boolean, name: String, omittable: Boolean, type: String, maxList: Int, batched: Boolean) on INPUT_FIELD_DEFINITION | FIELD_DEFINITION
type Query { members: [Member!]! @goField(name: "M", maxList: 2) }
type Member {
	id: ID!
	groups: [Group!]! @goField(name: "GroupsGQL", maxList: 10, batched: true)
	all: [Group!]! @goField(name: "AllGQL", batched: true)
}
type Group { id: ID! members: [Member!]! @goField(name: "MembersGQL", maxList: 10, batched: true) }
`

// TestCostListMaxList: an edge's graphql.MaxList is what it costs for each parent, so
// two levels of them pass, where 1000 for each could never; a lower Limits.MaxList holds.
func TestCostListMaxList(t *testing.T) {
	schema := gqlparser.MustLoadSchema(&ast.Source{Input: costListSDL})
	cost := func(query string, l veloxgql.Limits) int {
		t.Helper()
		doc, errs := gqlparser.LoadQueryWithRules(schema, query, nil)
		if len(errs) > 0 {
			t.Fatal(errs)
		}
		return gqlgenx.Cost(schema, doc.Operations[0], nil, l)
	}
	l := veloxgql.DefaultLimits()
	nested := `{ members { id groups { id members { id } } } }`
	// members: 1 + 2*(id + groups: 1 + 10*(id + members: 1 + 10*id)), and 3 statements.
	if got, want := cost(nested, l), 3*stmt+1+2*(1+1+10*(1+1+10)); got != want {
		t.Errorf("nested: cost %d, want %d", got, want)
	}
	if got, want := cost(`{ members { all { id } } }`, l), 2*stmt+1+2*(1+1000); got != want {
		t.Errorf("no MaxList: cost %d, want %d", got, want)
	}
	l.MaxList = 3
	if got, want := cost(`{ members { groups { id } } }`, l), 2*stmt+1+2*(1+3); got != want {
		t.Errorf("a lower Limits.MaxList: cost %d, want %d", got, want)
	}
}

// TestCostStatements: a field that runs a statement costs at least it, whatever
// first says, so that aliases cannot run statements cheaply.
func TestCostStatements(t *testing.T) {
	l := veloxgql.DefaultLimits()
	var aliases strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&aliases, "a%d: users(first: 0) { totalCount } ", i)
	}
	if got := costOf(t, `{ `+aliases.String()+` }`, nil, l); got <= l.MaxCost {
		t.Errorf("2000 aliases of first: 0 with a totalCount: cost %d, within MaxCost %d", got, l.MaxCost)
	}
	// The sums the documentation gives.
	for _, c := range []struct {
		name, query string
		want        int
	}{
		{"a list edge", `{ users(first: 100) { edges { node { friends { id } } } } }`, 100402},
		{"two list edges", `{ users(first: 100) { edges { node { a: friends { id } b: friends { id } } } } }`, 200602},
		{"two levels", `{ users(first: 100) { edges { node { posts(first: 100) { edges { node { id } } } } } } }`, 20502},
	} {
		if got := costOf(t, c.query, nil, l); got != c.want {
			t.Errorf("%s: cost %d, want %d", c.name, got, c.want)
		}
	}
	// One to-one edge under many parents is one batch.
	one := costOf(t, `{ users(first: 1) { edges { node { posts(first: 1) { edges { node { author { name } } } } } } } }`, nil, l)
	many := costOf(t, `{ users(first: 100) { edges { node { posts(first: 100) { edges { node { author { name } } } } } } } }`, nil, l)
	if many > l.MaxCost {
		t.Errorf("two levels of pages with a to-one edge: cost %d, over MaxCost %d (one row each: %d)", many, l.MaxCost, one)
	}
}

// TestCostInputs: an input object costs by its size, at each use, whether it is
// a literal or a variable; a variable reused does not evade it.
func TestCostInputs(t *testing.T) {
	const sdl = costSDL + `
input Where { and: [Where!] or: [Where!] name: String nameIn: [String!] }
extend type Query { filtered(first: Int, where: Where, names: [String!]): UserConnection! }`
	schema := gqlparser.MustLoadSchema(&ast.Source{Input: sdl})
	l := veloxgql.DefaultLimits()
	cost := func(query string, vars map[string]any) int {
		t.Helper()
		doc, errs := gqlparser.LoadQueryWithRules(schema, query, nil)
		if len(errs) > 0 {
			t.Fatalf("%s: %v", query, errs)
		}
		if vars != nil {
			var err error
			if vars, err = validator.VariableValues(schema, doc.Operations[0], vars); err != nil {
				t.Fatal(err)
			}
		}
		return gqlgenx.Cost(schema, doc.Operations[0], vars, l)
	}
	const base = stmt + 1 + 1 // filtered(first: 0) { totalCount } without its COUNT
	count := base + stmt
	lit := cost(`{ filtered(first: 0, where: {name: "a"}) { totalCount } }`, nil)
	if want := count + (1 + 1); lit != want {
		t.Errorf("a literal of one predicate: cost %d, want %d", lit, want)
	}
	const q = `query ($w: Where) { filtered(first: 0, where: $w) { totalCount } }`
	w := map[string]any{"and": []any{map[string]any{"name": "a"}, map[string]any{"nameIn": []any{"a", "b", "c"}}}}
	want := count + (1 + (1 + 1) + (1 + 3))
	if got := cost(q, map[string]any{"w": w}); got != want {
		t.Errorf("a variable: cost %d, want %d", got, want)
	}
	// One variable at two places costs twice.
	const two = `query ($w: Where) { a: filtered(first: 0, where: $w) { totalCount } b: filtered(first: 0, where: $w) { totalCount } }`
	if got := cost(two, map[string]any{"w": w}); got != 2*want {
		t.Errorf("a variable used twice: cost %d, want %d", got, 2*want)
	}
	// Inside a literal, and from its default.
	if got := cost(`query ($w: Where!) { filtered(first: 0, where: {or: [$w, $w]}) { totalCount } }`, map[string]any{"w": w}); got != count+1+2*(want-count) {
		t.Errorf("a variable in a literal: cost %d, want %d", got, count+1+2*(want-count))
	}
	if got := cost(`query ($w: Where = {name: "a"}) { filtered(first: 0, where: $w) { totalCount } }`, nil); got != lit {
		t.Errorf("a variable's default: cost %d, want %d", got, lit)
	}
	// A list of scalars is no input object.
	if got := cost(`{ filtered(first: 0, names: ["a", "b"]) { totalCount } }`, nil); got != count {
		t.Errorf("a scalar list: cost %d, want %d", got, count)
	}
	// In a fragment under two aliases.
	if got := cost(`query ($w: Where) { ...F } fragment F on Query { a: filtered(first: 0, where: $w) { totalCount } }`, map[string]any{"w": w}); got != want {
		t.Errorf("a variable in a fragment: cost %d, want %d", got, want)
	}
}

// fullIntrospection is GraphiQL's introspection query.
const fullIntrospection = `query IntrospectionQuery {
  __schema {
    description
    queryType { name }
    mutationType { name }
    subscriptionType { name }
    types { ...FullType }
    directives {
      name
      description
      isRepeatable
      locations
      args(includeDeprecated: true) { ...InputValue }
    }
  }
}
fragment FullType on __Type {
  kind
  name
  description
  fields(includeDeprecated: true) {
    name
    description
    args(includeDeprecated: true) { ...InputValue }
    type { ...TypeRef }
    isDeprecated
    deprecationReason
  }
  inputFields(includeDeprecated: true) { ...InputValue }
  interfaces { ...TypeRef }
  enumValues(includeDeprecated: true) { name description isDeprecated deprecationReason }
  possibleTypes { ...TypeRef }
}
fragment InputValue on __InputValue {
  name
  description
  type { ...TypeRef }
  defaultValue
  isDeprecated
  deprecationReason
}
fragment TypeRef on __Type {
  kind
  name
  ofType { kind name ofType { kind name ofType { kind name ofType { kind name ofType { kind name ofType { kind name ofType { kind name } } } } } } }
}`

// TestCostIntrospection: introspection costs what it selects, exactly, so that
// GraphiQL's query passes and a small aliased request does not.
func TestCostIntrospection(t *testing.T) {
	l := veloxgql.DefaultLimits()
	schema := gqlparser.MustLoadSchema(&ast.Source{Input: costSDL})
	types := len(schema.Types)
	for _, c := range []struct {
		name  string
		query string
		vars  map[string]any
		want  int
	}{
		{"__schema, one field", `{ __schema { queryType { name } } }`, nil, 1 + 1 + 1},
		{"__schema, the types", `{ __schema { types { name } } }`, nil, 1 + 1 + types},
		// User has eight fields, and id: ID! is a non-null of a name.
		{"__type", `{ __type(name: "User") { name fields { name } } }`, nil, 1 + 1 + 1 + 8},
		{"__type by variable", `query ($n: String!) { __type(name: $n) { name } }`, map[string]any{"n": "User"}, 1 + 1},
		{"__type of no type", `{ __type(name: "Nope") { name fields { name } } }`, nil, 1},
		{"a named type has no ofType", `{ __type(name: "User") { ofType { name } } }`, nil, 1 + 1},
		// Post.author: User!: a non-null, then a name, then no more.
		{"ofType", `{ __type(name: "PostEdge") { fields { type { ofType { ofType { name } } } } } }`, nil, 1 + 1 + 2*(1+1+1)},
		{"@skip", `{ __schema { types @skip(if: true) { name } } }`, nil, 1},
		{"__typename", `{ __schema { __typename } }`, nil, 1 + 1},
	} {
		if got := costOf(t, c.query, c.vars, l); got != c.want {
			t.Errorf("%s: cost %d, want %d", c.name, got, c.want)
		}
	}

	full := costOf(t, fullIntrospection, nil, l)
	if full <= types || full > l.MaxCost {
		t.Errorf("GraphiQL's query: cost %d, want more than %d and within MaxCost %d", full, types, l.MaxCost)
	}

	// The kind of request that took 1.6 GB: aliases of a selection nested as deep
	// as gqlparser's rule allows, in 4 KB, on a schema of many types with many
	// fields. Each field is a list of the next type.
	var big strings.Builder
	big.WriteString(`type Query { t0: T0! }` + "\n")
	for i := range 50 {
		fmt.Fprintf(&big, "type T%d {", i)
		for j := range 40 {
			fmt.Fprintf(&big, " f%d: [T%d!]!", j, (i+1)%50)
		}
		big.WriteString(" }\n")
	}
	bigSchema := gqlparser.MustLoadSchema(&ast.Source{Input: big.String()})
	const deep = `fields { name args { name } type { kind ofType { ofType { ofType { name fields { name args { name } type { kind name } } } } } } }`
	var attack strings.Builder
	for i := range 25 {
		fmt.Fprintf(&attack, "a%d: __schema { types { %s } } ", i, deep)
	}
	if attack.Len() > 4096 {
		t.Fatalf("the attack is %d bytes", attack.Len())
	}
	doc, errs := gqlparser.LoadQueryWithRules(bigSchema, `{ `+attack.String()+` }`, nil)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if got := gqlgenx.Cost(bigSchema, doc.Operations[0], nil, l); got <= l.MaxCost {
		t.Errorf("the aliased request: cost %d, within MaxCost %d", got, l.MaxCost)
	}
	// Fragments that spread twice over cost each spread, and walk once.
	var dag strings.Builder
	for i := range 40 {
		fmt.Fprintf(&dag, "fragment F%d on __Type { name ...F%d ...F%d } ", i, i+1, i+1)
	}
	dag.WriteString(`fragment F40 on __Type { name }`)
	if got := costOf(t, `{ __schema { types { ...F0 } } } `+dag.String(), nil, l); got <= l.MaxCost {
		t.Errorf("a fragment DAG: cost %d, within MaxCost", got)
	}
}

// TestCostIntrospectionStopsAtItsLimit: a walk that passes MaxIntrospectionCost
// saturates.
func TestCostIntrospectionStopsAtItsLimit(t *testing.T) {
	l := veloxgql.DefaultLimits()
	l.MaxIntrospectionCost = 5
	if got := costOf(t, `{ __schema { types { name } } }`, nil, l); got != saturated {
		t.Errorf("cost %d, want the saturated %d", got, saturated)
	}
	if got := costOf(t, `{ __schema { queryType { name } } }`, nil, l); got != 3 {
		t.Errorf("under the limit: cost %d", got)
	}
}

// saturating is a query whose cost saturates by itself.
const saturating = `users(first: 1000000) { edges { node { posts(first: 1000000) { edges { node { author { posts(first: 1000000) { edges { node { author { posts(first: 1000000) { edges { node { author { posts(first: 1000000) { totalCount } } } } } } } } } } } } } } } }`

// saturatingUser is a selection on a User whose cost saturates by itself.
const saturatingUser = `posts(first: 1000000) { edges { node { author { posts(first: 1000000) { edges { node { author { posts(first: 1000000) { edges { node { author { posts(first: 1000000) { totalCount } } } } } } } } } } } } }`

// TestCostSaturationAdds: sums of saturated costs stay saturated and never
// wrap to a negative cost, which would pass any MaxCost.
func TestCostSaturationAdds(t *testing.T) {
	l := veloxgql.DefaultLimits()
	for _, c := range []struct{ name, query string }{
		{"two aliases", `{ a: ` + saturating + ` b: ` + saturating + ` }`},
		{"three aliases", `{ a: ` + saturating + ` b: ` + saturating + ` c: ` + saturating + ` }`},
		{"four aliases", `{ a: ` + saturating + ` b: ` + saturating + ` c: ` + saturating + ` d: ` + saturating + ` }`},
		{"under a multiplier", `{ users(first: 100) { edges { node { posts(first: 100) { edges { node { author { a: ` + saturatingUser + ` b: ` + saturatingUser + ` } } } } } } } }`},
		{"a saturated fragment spread twice", `{ ...F ...F } fragment F on Query { ` + saturating + ` }`},
	} {
		if got := costOf(t, c.query, nil, l); got != saturated {
			t.Errorf("%s: cost %d, want %d", c.name, got, saturated)
		}
	}
}

// TestCostJSONNumber: variables as gqlgen decodes them over HTTP are
// json.Number, and are read.
func TestCostJSONNumber(t *testing.T) {
	l := veloxgql.DefaultLimits()
	const q = `query ($n: Int) { users(first: $n) { edges { node { name } } } }`
	if got, want := costOf(t, q, map[string]any{"n": json.Number("7")}, l), stmt+1+1+7*2; got != want {
		t.Errorf("json.Number 7: cost %d, want %d", got, want)
	}
}

// TestCostNegativeFirst: a negative first is refused by the resolver, and
// counts as 0 here.
func TestCostNegativeFirst(t *testing.T) {
	l := veloxgql.DefaultLimits()
	if got := costOf(t, `{ users(first: -5) { edges { node { name } } } }`, nil, l); got != stmt+1+1 {
		t.Errorf("first: -5: cost %d, want %d", got, stmt+1+1)
	}
}

// TestCostConnectionWithoutArguments: a field of a connection type that has
// no first and last arguments costs MaxPage, the safer value.
func TestCostConnectionWithoutArguments(t *testing.T) {
	schema := gqlparser.MustLoadSchema(&ast.Source{Input: costSDL + `extend type User { allPosts: PostConnection! }`})
	doc, errs := gqlparser.LoadQueryWithRules(schema, `{ users(first: 1) { edges { node { allPosts { totalCount } } } } }`, nil)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	l := veloxgql.DefaultLimits()
	if got, want := gqlgenx.Cost(schema, doc.Operations[0], nil, l), 3*stmt+1+1+1*(1+(1+1)); got != want {
		t.Errorf("cost %d, want %d", got, want)
	}
}

// TestCostSelectsOperation: CostLimit costs the operation gqlgen
// selected, not the first of the document, and refuses a saturated one.
func TestCostSelectsOperation(t *testing.T) {
	sqlDB, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db := velox.Open(velox.SQLite, sqlDB, veloxgql.WithLimits(veloxgql.Limits{MaxCost: 300}))
	ext := gqlgenx.CostLimit(db).(graphql.OperationContextMutator)
	schema := gqlparser.MustLoadSchema(&ast.Source{Input: costSDL})
	if err := ext.(graphql.HandlerExtension).Validate(&graphql.ExecutableSchemaMock{SchemaFunc: func() *ast.Schema { return schema }}); err != nil {
		t.Fatal(err)
	}
	doc, errs := gqlparser.LoadQueryWithRules(schema, `query Cheap { users(first: 1) { totalCount } } query Dear { users(first: 100) { edges { node { name } } } } query Huge { a: `+saturating+` b: `+saturating+` }`, nil)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	for name, refused := range map[string]bool{"Cheap": false, "Dear": true, "Huge": true} {
		op := doc.Operations.ForName(name)
		err := ext.MutateOperationContext(context.Background(), &graphql.OperationContext{Operation: op, Doc: doc, OperationName: name})
		if (err != nil) != refused {
			t.Errorf("%s: error %v, refused want %v", name, err, refused)
		}
	}
}

// FuzzCost: for any query that validates against costSDL and any limits, Cost
// is in [0, saturated], is the same when asked twice, and does not fall when
// MaxPage or MaxList rises (monotone in the multipliers: every term is a
// non-negative sum or product, and saturation keeps the order).
func FuzzCost(f *testing.F) {
	for _, q := range []string{
		`{ users(first: 10) { edges { node { name } } } }`,
		`{ users { edges { node { name } } } }`,
		`{ users(last: 5) { edges { node { name } } } }`,
		`{ users(first: 10) { edges { node { posts(first: 2) { totalCount } } } } }`,
		`{ users(first: 4) { totalCount pageInfo { hasNextPage } } }`,
		`{ users(first: 0) { edges { node { name } } } }`,
		`{ users(first: -5) { edges { node { name } } } }`,
		`query ($n: Int) { users(first: $n) { edges { node { name } } } }`,
		`query ($n: Int = 3) { users(first: $n) { totalCount } }`,
		`{ a: users(first: 10) { edges { node { name } } } b: users(first: 10) { edges { node { name } } } }`,
		`{ users(first: 1) { edges { node { ...F } } } } fragment F on User { name posts(first: 10) { totalCount } }`,
		`{ users(first: 1) { edges { node { ...F0 } } } } fragment F0 on User { name ...F1 ...F1 } fragment F1 on User { name ...F2 ...F2 } fragment F2 on User { name }`,
		`{ users(first: 1000000) { edges { node { posts(first: 1000000) { edges { node { author { posts(first: 1000000) { edges { node { author { posts(first: 1000000) { totalCount } } } } } } } } } } } } }`,
		`{ node(id: "x") { ... on User { posts { totalCount } } ... on Post { title } } }`,
		`{ users(first: 2) @skip(if: true) { totalCount } }`,
		`{ users(first: 2) @include(if: false) { totalCount } }`,
		`{ users(first: 2) @skip(if: false) @include(if: true) { totalCount } }`,
		`query ($s: Boolean!) { users(first: 2) @skip(if: $s) { totalCount } }`,
		`{ users(first: 2) { totalCount } ... @include(if: false) { node(id: "x") { id } } }`,
		`{ ...F @skip(if: true) users(first: 1) { totalCount } } fragment F on Query { many: users(first: 5) { totalCount } }`,
		`{ users(first: 2) { totalCount edges @skip(if: true) { node { name } } } }`,
		`{ nodes(ids: ["a", "b", "c"]) { id } }`,
		`{ users(first: 1) { edges { node { friends { name } tags } } } }`,
		`{ __schema { types { name } } __typename }`,
		`{ __schema { types { name fields { name args { name type { kind ofType { name } } } type { kind ofType { name } } } } directives { name args { name } } } }`,
		`{ __type(name: "User") { name fields { name } interfaces { name } possibleTypes { name } enumValues { name } inputFields { name } } }`,
		`{ __type(name: "Node") { possibleTypes { name ...T } } } fragment T on __Type { kind ...U ...U } fragment U on __Type { name }`,
		`{ users(first: 2) { ...C } } fragment C on UserConnection { totalCount edges { node { name } } }`,
		`{ a: users(first: 2) { ...C } b: users(first: 5) { ...C } } fragment C on UserConnection { edges { node { name } } }`,
		`{ users(first: 3) { edges { node { profile { recent { preview { author { name } } } } } } } }`,
		`{ users(first: 9) { edges { node { feed(first: 4) { totalCount edges { node { preview { id } } } } } } } }`,
	} {
		f.Add(q, uint8(7), uint8(20))
		f.Add(q, uint8(0), uint8(0))
		f.Add(q, uint8(255), uint8(255))
	}
	schema := gqlparser.MustLoadSchema(&ast.Source{Input: costSDL})
	f.Fuzz(func(t *testing.T, query string, maxPage, maxList uint8) {
		doc, errs := gqlparser.LoadQueryWithRules(schema, query, nil)
		if len(errs) > 0 {
			t.Skip()
		}
		l1 := veloxgql.Limits{MaxPage: int(maxPage), MaxList: int(maxList)}
		l2 := veloxgql.Limits{MaxPage: int(maxPage) + 1, MaxList: int(maxList) + 1}
		for _, op := range doc.Operations {
			c1 := gqlgenx.Cost(schema, op, nil, l1)
			if c1 < 0 || c1 > saturated {
				t.Fatalf("%q under %+v: cost %d is outside [0, %d]", query, l1, c1, saturated)
			}
			if again := gqlgenx.Cost(schema, op, nil, l1); again != c1 {
				t.Fatalf("%q under %+v: cost %d, then %d", query, l1, c1, again)
			}
			if c2 := gqlgenx.Cost(schema, op, nil, l2); c2 < c1 || c2 > saturated {
				t.Fatalf("%q: cost %d under %+v but %d under %+v", query, c1, l1, c2, l2)
			}
		}
	})
}

// TestCostInputWeighs: an object weighs what its input type does, nested too, as
// gqlgen does work for each field of the type; a string by its bytes, so that a large
// one used many times is refused; a JSON scalar's objects by their nodes.
func TestCostInputWeighs(t *testing.T) {
	var wide strings.Builder
	for i := range 40 {
		fmt.Fprintf(&wide, "f%d: String ", i)
	}
	schema := gqlparser.MustLoadSchema(&ast.Source{Input: costSDL + `
scalar JSON
input Wide { or: [Wide!] not: Wide j: JSON name: String ` + wide.String() + ` }
extend type Query { filtered(where: Wide): UserConnection! }`})
	cost := func(query string, vars map[string]any) int {
		t.Helper()
		doc, errs := gqlparser.LoadQueryWithRules(schema, query, nil)
		if len(errs) > 0 {
			t.Fatalf("%s: %v", query, errs)
		}
		return gqlgenx.Cost(schema, doc.Operations[0], vars, veloxgql.DefaultLimits())
	}
	const byVar = `query ($w: Wide) { filtered(where: $w) { totalCount } }`
	base := cost(`{ filtered { totalCount } }`, nil)
	const obj = 1 + 44/16 // of Wide
	for _, c := range []struct {
		name string
		lit  string
		v    any
		want int
	}{
		{"empty", `{}`, map[string]any{}, obj},
		{"nested", `{not: {}}`, map[string]any{"not": map[string]any{}}, 2 * obj},
		{"a list", `{or: [{}, {}]}`, map[string]any{"or": []any{map[string]any{}, map[string]any{}}}, 3 * obj},
		{"a short string", `{name: "a"}`, map[string]any{"name": "a"}, obj + 1},
		{"a string of 1 KB", `{name: "` + strings.Repeat("s", 1024) + `"}`, map[string]any{"name": strings.Repeat("s", 1024)}, obj + 1 + 8},
		{"a JSON scalar", `{j: {a: {b: 1}}}`, map[string]any{"j": map[string]any{"a": map[string]any{"b": 1}}}, obj + 3},
		{"an unknown key of a JSON scalar", `{j: {name: {}}}`, map[string]any{"j": map[string]any{"name": map[string]any{}}}, obj + 2},
	} {
		if got := cost(`{ filtered(where: `+c.lit+`) { totalCount } }`, nil) - base; got != c.want {
			t.Errorf("%s, a literal: cost %d, want %d", c.name, got, c.want)
		}
		if got := cost(byVar, map[string]any{"w": c.v}) - base; got != c.want {
			t.Errorf("%s, a variable: cost %d, want %d", c.name, got, c.want)
		}
	}
	// A string of 1 MB at 30 places is 30 MB, read for each.
	long := strings.Repeat("s", 1<<20-100)
	var uses strings.Builder
	for i := range 30 {
		fmt.Fprintf(&uses, "a%d: filtered(where: $w) { totalCount } ", i)
	}
	if got, most := cost(`query ($w: Wide) { `+uses.String()+` }`, map[string]any{"w": map[string]any{"name": long}}), veloxgql.DefaultLimits().MaxCost; got < most {
		t.Errorf("a string of 1 MB at 30 places: cost %d, under %d", got, most)
	}
}

// TestCostDeleteStatements: a delete<T> sends a check and a statement for each join
// its type has connections to, as the generated code does, beyond its own.
func TestCostDeleteStatements(t *testing.T) {
	schema := gqlparser.MustLoadSchema(&ast.Source{Input: `
type PageInfo { hasNextPage: Boolean! }
type LabelEdge { node: Label cursor: String! }
type LabelConnection { edges: [LabelEdge] pageInfo: PageInfo! totalCount: Int! }
type Label { id: ID! }
type Post { id: ID! labels: LabelConnection! likes: [Label!] author: Label }
type Query { post: Post }
type Mutation { deletePost(id: ID!): ID! deleteLabel(id: ID!): ID! deleteNothing(id: ID!): ID! }
`})
	cost := func(query string) int {
		t.Helper()
		doc, errs := gqlparser.LoadQueryWithRules(schema, query, nil)
		if len(errs) > 0 {
			t.Fatalf("%s: %v", query, errs)
		}
		return gqlgenx.Cost(schema, doc.Operations[0], nil, veloxgql.DefaultLimits())
	}
	if got, want := cost(`mutation { deletePost(id: "1") }`), 1+100+300; got != want {
		t.Errorf("two joins: cost %d, want %d", got, want)
	}
	if got, want := cost(`mutation { deleteLabel(id: "1") }`), 1+100; got != want {
		t.Errorf("no joins: cost %d, want %d", got, want)
	}
	if got, want := cost(`mutation { deleteNothing(id: "1") }`), 1+100; got != want {
		t.Errorf("no such type: cost %d, want %d", got, want)
	}
}
