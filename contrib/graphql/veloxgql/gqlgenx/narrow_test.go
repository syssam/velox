package gqlgenx_test

import (
	"context"
	"slices"
	"testing"

	"github.com/syssam/velox/contrib/graphql/veloxgql/internal/gqlcore"
)

// narrowSDL is the schema of the tests of a selection read through a field
// that returns a union, as a federation subgraph's _entities does, and
// through one that returns an object.
const narrowSDL = `
type Query {
	entities: [Entity]!
	person: Person!
}
union Entity = Person | Pet
type Person { id: ID! name: String! age: Int! }
type Pet { id: ID! name: String! }
`

// selectedOf runs query against narrowSDL, with field the root field whose
// resolver reads the fields selected on each of the types Person and Pet, and
// returns what it read.
func selectedOf(t *testing.T, field, query string) (person, pet []string, personOK, petOK bool) {
	t.Helper()
	ran := false
	srv := serveSchema(testSchemaOf(narrowSDL, map[string]resolver{
		field: func(ctx context.Context, _ map[string]any) (any, error) {
			ran = true
			person, personOK = gqlcore.Selected(ctx, "Person")
			pet, petOK = gqlcore.Selected(ctx, "Pet")
			if field == "entities" {
				return []any{1}, nil
			}
			return 1, nil
		},
	}))
	if out := post(t, context.Background(), srv, query); !ran {
		t.Fatalf("the resolver of %s did not run: %s", field, out)
	}
	return person, pet, personOK, petOK
}

// TestSelectedUnion: a field that returns a union is read through the
// fragments on each type, as graphql-go's is, and not at all for a type no
// field of the selection is selected on.
func TestSelectedUnion(t *testing.T) {
	for _, c := range []struct {
		name, query     string
		person, pet     []string
		personOK, petOK bool
	}{
		{
			name:   "a fragment on each type",
			query:  `{ entities { __typename ... on Person { name } ... on Pet { id } } }`,
			person: []string{"name"}, personOK: true,
			pet: []string{"id"}, petOK: true,
		},
		{
			name:   "fragments on one type are merged",
			query:  `{ entities { ... on Person { id } ... on Person { name } ... on Pet { id } } }`,
			person: []string{"id", "name"}, personOK: true,
			pet: []string{"id"}, petOK: true,
		},
		{
			// Without the server's schema the source cannot tell that Person is
			// one of the union's types: every column is read.
			name:  "a type no fragment names is not known to be in the union",
			query: `{ entities { __typename ... on Pet { id } } }`,
			pet:   []string{"id"}, petOK: true,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			person, pet, personOK, petOK := selectedOf(t, "entities", c.query)
			if personOK != c.personOK || !slices.Equal(person, c.person) {
				t.Errorf("Person: %v, %v; want %v, %v", person, personOK, c.person, c.personOK)
			}
			if petOK != c.petOK || !slices.Equal(pet, c.pet) {
				t.Errorf("Pet: %v, %v; want %v, %v", pet, petOK, c.pet, c.petOK)
			}
		})
	}
}

// TestSelectedOtherType: a field that returns an object is not read as the
// fields of another type, though it selects a field named as that type's.
func TestSelectedOtherType(t *testing.T) {
	person, pet, personOK, petOK := selectedOf(t, "person", `{ person { name } }`)
	if !personOK || !slices.Equal(person, []string{"name"}) {
		t.Errorf("Person: %v, %v; want [name], true", person, personOK)
	}
	if petOK || pet != nil {
		t.Errorf("Pet: %v, %v; want no selection: a Person's fields are not a Pet's", pet, petOK)
	}
}
