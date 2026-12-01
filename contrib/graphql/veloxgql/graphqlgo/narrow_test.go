package graphqlgo_test

import (
	"context"
	"strings"
	"testing"

	"github.com/syssam/graphql-go"

	"github.com/syssam/velox"
	"github.com/syssam/velox/contrib/graphql/veloxgql/gqlgraph"
)

// narrowSDL is a schema whose fields read through the application's own
// queries, as a federation subgraph's _entities does: one returns a union,
// and one a list of the type itself. A Post has a field the application
// resolves, shout, which may read any column.
const narrowSDL = `
union Entity = Author | Post
interface Node { id: ID! }
type Query {
	entities(ids: [ID!]!): [Entity]!
	nodes(ids: [ID!]!): [Node!]!
	posts(ids: [ID!]!): [Post!]!
	other(ids: [ID!]!): [Post!]!
}
type Author implements Node { id: ID! name: String! }
type Post implements Node { id: ID! title: String! shout: String! }
`

// narrowServer serves narrowSDL on db. Its resolvers narrow their own
// queries by the selection, as velox-graphql's generated Narrow does.
func narrowServer(t *testing.T, db *velox.DB) server {
	t.Helper()
	type idsArgs struct{ IDs []int64 }
	// both reads authors, then posts, as a federation subgraph's loader does.
	both := func(ctx context.Context, _ graphql.Root, a idsArgs) ([]any, error) {
		var out []any
		aq := gqlgraph.Narrow(ctx, db.Query[author]().Where(idIn[author](a.IDs)).AllowUnbounded(), &authorType)
		as, err := aq.All(ctx)
		if err != nil {
			return nil, err
		}
		for _, x := range as {
			out = append(out, x)
		}
		pq := gqlgraph.Narrow(ctx, db.Query[post]().Where(idIn[post](a.IDs)).AllowUnbounded(), &postType)
		ps, err := pq.All(ctx)
		if err != nil {
			return nil, err
		}
		for _, x := range ps {
			out = append(out, x)
		}
		return out, nil
	}
	s, err := graphql.NewSchema(graphql.SDL(narrowSDL),
		graphql.Query(
			graphql.ResolveArgs("entities", both),
			graphql.ResolveArgs("nodes", both),
			// other narrows an Author query inside a field that returns Post.
			graphql.ResolveArgs("other", func(ctx context.Context, _ graphql.Root, a idsArgs) ([]*post, error) {
				_, err := gqlgraph.Narrow(ctx, db.Query[author]().Where(idIn[author](a.IDs)).AllowUnbounded(), &authorType).All(ctx)
				return nil, err
			}),
			graphql.ResolveArgs("posts", func(ctx context.Context, _ graphql.Root, a idsArgs) ([]*post, error) {
				return gqlgraph.Narrow(ctx, db.Query[post]().Where(idIn[post](a.IDs)).AllowUnbounded(), &postType).All(ctx)
			}),
		),
		graphql.Object[author]("Author",
			graphql.Field("id", func(a *author) int64 { return a.ID }),
			graphql.Field("name", func(a *author) string { return a.Name }),
		),
		graphql.Object[post]("Post",
			graphql.Field("id", func(p *post) int64 { return p.ID }),
			graphql.Field("title", func(p *post) string { return p.Title }),
			graphql.Resolve("shout", func(_ context.Context, p *post) (string, error) {
				// Reads a column the client did not select.
				return strings.ToUpper(p.Title) + "!", nil
			}),
		),
	)
	if err != nil {
		t.Fatal(err)
	}
	return executorServer(newExecutor(s))
}

// idIn is the condition that a row's id is one of ids.
func idIn[E any](ids []int64) velox.Pred[E] {
	vs := make([]any, len(ids))
	for i, id := range ids {
		vs[i] = id
	}
	return velox.Pred[E](velox.FieldIn("id", vs...))
}

// selectOf returns the column list of the statement that reads table, "" when
// none does.
func selectOf(stmts []string, table string) string {
	for _, s := range stmts {
		if strings.Contains(s, `FROM "`+table+`"`) {
			_, rest, _ := strings.Cut(s, "SELECT ")
			cols, _, _ := strings.Cut(rest, " FROM")
			return cols
		}
	}
	return ""
}

// TestNarrowUnion: a field that returns a union is read through the fragments on
// each type, so a query the application writes reads only the columns they
// select: the key, which is always read, and the columns of the selected
// fields.
func TestNarrowUnion(t *testing.T) {
	for _, c := range []struct {
		name, query    string
		authors, posts string // the columns read
		wantData       string
	}{
		{
			name:     "a fragment on each type",
			query:    `{ entities(ids: [1, 11]) { __typename ... on Author { name } ... on Post { title } } }`,
			authors:  `"id", "name"`,
			posts:    `"id", "title"`,
			wantData: `{"data":{"entities":[{"__typename":"Author","name":"ann"},{"__typename":"Post","title":"a1"}]}}`,
		},
		{
			name:     "fragments on one type are merged",
			query:    `{ entities(ids: [11]) { ... on Post { id } ... on Post { title } } }`,
			authors:  `"id"`,
			posts:    `"id", "title"`,
			wantData: `{"data":{"entities":[{"id":"11","title":"a1"}]}}`,
		},
		{
			name:     "nothing but the type name reads the key alone",
			query:    `{ entities(ids: [11]) { __typename } }`,
			authors:  `"id"`,
			posts:    `"id"`,
			wantData: `{"data":{"entities":[{"__typename":"Post"}]}}`,
		},
		{
			// shout is the application's own: it may read any column.
			name:     "a field of the application's own reads every column",
			query:    `{ entities(ids: [11]) { ... on Post { shout } } }`,
			authors:  `"id"`,
			posts:    `"id", "author_id", "title"`,
			wantData: `{"data":{"entities":[{"shout":"A1!"}]}}`,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			db, log := modelDB(t)
			srv := narrowServer(t, db)
			out := srv(t, withResolverDB(context.Background(), db), c.query, nil)
			st, _ := log.take()
			if out != c.wantData {
				t.Errorf("response %s, want %s", out, c.wantData)
			}
			if got := selectOf(st, "authors"); got != c.authors {
				t.Errorf("authors read %s, want %s (statements %q)", got, c.authors, st)
			}
			if got := selectOf(st, "posts"); got != c.posts {
				t.Errorf("posts read %s, want %s (statements %q)", got, c.posts, st)
			}
		})
	}
}

// TestNarrow: a field that returns the type itself narrows the same way, and
// a call outside a GraphQL field is left as it is.
func TestNarrow(t *testing.T) {
	db, log := modelDB(t)
	srv := narrowServer(t, db)
	out := srv(t, withResolverDB(context.Background(), db), `{ posts(ids: [11, 13]) { title } }`, nil)
	st, _ := log.take()
	if want := `{"data":{"posts":[{"title":"a1"},{"title":"b1"}]}}`; out != want {
		t.Errorf("response %s, want %s", out, want)
	}
	if got := selectOf(st, "posts"); got != `"id", "title"` {
		t.Errorf("posts read %s, want the key and the title (statements %q)", got, st)
	}

	// Outside a field there is no selection: every column.
	rows, err := gqlgraph.Narrow(context.Background(), db.Query[post]().Where(idIn[post]([]int64{11})).AllowUnbounded(), &postType).All(context.Background())
	if err != nil || len(rows) != 1 || rows[0].AuthorID != 1 {
		t.Errorf("outside a field: %v, %+v; want every column", err, rows)
	}
	st, _ = log.take()
	if got := selectOf(st, "posts"); got != `"id", "author_id", "title"` {
		t.Errorf("outside a field: posts read %s, want every column", got)
	}
}

// TestNarrowOtherType: a field that returns another concrete type is not read
// as the entity's, though it selects a field named as the entity's: every
// column is read.
func TestNarrowOtherType(t *testing.T) {
	db, log := modelDB(t)
	srv := narrowServer(t, db)
	srv(t, withResolverDB(context.Background(), db), `{ other(ids: [1]) { id } }`, nil)
	st, _ := log.take()
	if got := selectOf(st, "authors"); got != `"id", "name"` {
		t.Errorf("authors read %s, want every column (statements %q)", got, st)
	}
}

// TestNarrowInterface: a field that returns an interface is read as a union
// is: the fragments on the type, and on the interface it implements, select.
func TestNarrowInterface(t *testing.T) {
	db, log := modelDB(t)
	srv := narrowServer(t, db)
	out := srv(t, withResolverDB(context.Background(), db), `{ nodes(ids: [1, 11]) { __typename id ... on Post { title } } }`, nil)
	st, _ := log.take()
	if want := `{"data":{"nodes":[{"__typename":"Author","id":"1"},{"__typename":"Post","id":"11","title":"a1"}]}}`; out != want {
		t.Errorf("response %s, want %s", out, want)
	}
	if got := selectOf(st, "authors"); got != `"id"` {
		t.Errorf("authors read %s, want the key (statements %q)", got, st)
	}
	if got := selectOf(st, "posts"); got != `"id", "title"` {
		t.Errorf("posts read %s, want the key and the title (statements %q)", got, st)
	}
}
