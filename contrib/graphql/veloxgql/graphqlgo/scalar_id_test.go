package graphqlgo_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/syssam/graphql-go"

	"github.com/syssam/velox/contrib/graphql/veloxgql/graphqlgo"
)

// uuidRow is a row of an entity keyed by a UUID.
type uuidRow struct{ ID uuid.UUID }

// TestScalarsUUIDKey: under Scalars, a UUID-keyed entity's ID binds to
// uuid.UUID, as gqlgen binds it, both written and read; ScalarsOnly("UUID")
// binds it too. A value that is not a UUID is the client's error.
func TestScalarsUUIDKey(t *testing.T) {
	const sdl = `scalar Time
scalar UUID
scalar Bytes
scalar Uint64
type Query { row(id: ID!): Row! }
type Row { id: ID! }`
	for name, opt := range map[string]graphql.SchemaOption{"Scalars": graphqlgo.Scalars(), "ScalarsOnly": graphqlgo.ScalarsOnly("UUID")} {
		type rowArgs struct{ ID uuid.UUID }
		s, err := graphql.NewSchema(graphql.SDL(sdl), opt,
			graphql.Query(graphql.ResolveArgs("row", func(_ context.Context, _ graphql.Root, a rowArgs) (*uuidRow, error) {
				return &uuidRow{ID: a.ID}, nil
			})),
			graphql.Object[uuidRow]("Row", graphql.Field("id", func(r *uuidRow) uuid.UUID { return r.ID })),
		)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		srv := executorServer(newExecutor(s, graphql.WithErrorPresenter(graphqlgo.ErrorPresenter(nil))))
		const q = `query($id: ID!) { row(id: $id) { id } }`
		if out, want := srv(t, context.Background(), q, map[string]any{"id": "0F8FAD5B-D9CB-469F-A165-70867728950E"}),
			`{"data":{"row":{"id":"0f8fad5b-d9cb-469f-a165-70867728950e"}}}`; out != want {
			t.Errorf("%s:\n got %s\nwant %s", name, out, want)
		}
		if out := srv(t, context.Background(), q, map[string]any{"id": "7"}); !contains([]string{out}, `"errors"`) {
			t.Errorf("%s: a non-UUID ID: %s", name, out)
		}
	}
}
