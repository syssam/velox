package sdl

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"github.com/syssam/velox/contrib/graphql/internal/modeltest"
	"github.com/syssam/velox/plugin"
)

// viaModel is modeltest's model with two Vias: User.liked_posts, through
// Like, and Post.author_friend, to one, through User.
func viaModel(t *testing.T) *plugin.Model {
	t.Helper()
	m := modeltest.Model(t)
	for _, e := range m.Entities {
		switch e.Name {
		case "User":
			e.Vias = []*plugin.Via{{Name: "liked_posts", GoName: "LikedPosts", Target: "Post", Path: []string{"likes", "post"}, Through: "Like", Comment: "The posts the user liked."}}
		case "Post":
			e.Vias = []*plugin.Via{{Name: "author_friend", GoName: "AuthorFriend", Target: "User", Path: []string{"author", "best_friend"}, Unique: true, Through: "User"}}
		}
	}
	return m
}

// A Via is a field of its type, a connection or a nullable object, and in
// no input, filter or order.
func TestViaField(t *testing.T) {
	got, err := Render(viaModel(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"""The posts the user liked."""` + "\n  likedPosts(after: Cursor",
		"  authorFriend: Account @goField(batched: true)\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q", want)
		}
	}
	for _, absent := range []string{"likedPostIDs", "hasLikedPosts", "authorFriendID", "hasAuthorFriend", "LIKED_POSTS"} {
		if strings.Contains(got, absent) {
			t.Errorf("%q is written", absent)
		}
	}
}

// WithVias appends a model's Vias to its entities' Edges once, and leaves
// the model it is given as it was.
func TestWithVias(t *testing.T) {
	m := viaModel(t)
	edges := map[string]int{}
	for _, e := range m.Entities {
		edges[e.Name] = len(e.Edges)
	}
	w := WithVias(m)
	if WithVias(w) != w {
		t.Error("WithVias of its own result made another model")
	}
	plain := modeltest.Model(t)
	if WithVias(plain) != plain {
		t.Error("WithVias of a model without Vias made another model")
	}
	for i, e := range w.Entities {
		if n := len(m.Entities[i].Edges); n != edges[e.Name] {
			t.Errorf("%s's Edges changed to %d", e.Name, n)
		}
		if len(e.Edges) != edges[e.Name]+len(e.Vias) {
			t.Errorf("%s has %d edges, want %d", e.Name, len(e.Edges), edges[e.Name]+len(e.Vias))
		}
		for k, v := range e.Vias {
			if i := edges[e.Name] + k; e.Edges[i].Name != v.Name || !isVia(e, i) || isVia(e, i-1) {
				t.Errorf("%s's edge %d = %s, want the Via %s", e.Name, i, e.Edges[i].Name, v.Name)
			}
		}
	}
}

// A filter or an order on a Via is refused.
func TestViaRefusesFilterAndOrder(t *testing.T) {
	for _, c := range []struct{ ann, want string }{
		{`{"where_edge":true}`, `schema User, edge liked_posts: graphql.WhereEdge on a Via: velox-graphql writes no filter by a Via; filter by the edges it is derived from`},
		{`{"order_field":"LIKED"}`, `schema User, edge liked_posts: graphql.OrderField on a Via: velox-graphql writes no order by a Via; order by the edges it is derived from`},
		{`{"order_via":[{"field":"title"}]}`, `schema User, edge liked_posts: graphql.OrderVia on a Via: velox-graphql writes no order by a Via; order by the edges it is derived from`},
	} {
		m := viaModel(t)
		for _, e := range m.Entities {
			if e.Name == "User" {
				e.Vias[0].Annotations = map[string]json.RawMessage{"graphql": json.RawMessage(c.ann)}
			}
		}
		if _, err := Render(m); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %s", c.ann, err, c.want)
		}
	}
	m := viaModel(t)
	for _, e := range m.Entities {
		if e.Name == "User" {
			e.Annotations["graphql"] = mergeJSON(t, e.Annotations["graphql"], `{"where_input_edges":["liked_posts"]}`)
		}
	}
	want := `graphql.WhereInputEdges("liked_posts"): it is a Via, which velox-graphql writes no filter by`
	if _, err := Render(m); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("WhereInputEdges: got %v, want %s", err, want)
	}
}

// mergeJSON is the JSON object a with b's keys set.
func mergeJSON(t *testing.T, a json.RawMessage, b string) json.RawMessage {
	t.Helper()
	x := map[string]json.RawMessage{}
	if len(a) > 0 {
		if err := json.Unmarshal(a, &x); err != nil {
			t.Fatal(err)
		}
	}
	var y map[string]json.RawMessage
	if err := json.Unmarshal([]byte(b), &y); err != nil {
		t.Fatal(err)
	}
	maps.Copy(x, y)
	out, err := json.Marshal(x)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
