package codegen

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/schema"
	"github.com/syssam/velox/schema/edge"
	"github.com/syssam/velox/schema/field"
)

// The schemas of the Via tests: a vOrg has vTeams, each with vMembers and
// vTags, many-to-many.

type vOrg struct{ schema.Schema }

func (vOrg) Fields() []schema.Field { return []schema.Field{field.String("name")} }
func (vOrg) Edges() []schema.Edge {
	return []schema.Edge{
		edge.To("teams", vTeam.Type),
		edge.Via("members", "teams", "members"),
		edge.Via("big_teams", "teams").Where(velox.FieldGT("size", 10)),
	}
}

type vTeam struct{ schema.Schema }

func (vTeam) Fields() []schema.Field {
	return []schema.Field{field.Int("size"), field.Int64("org_id")}
}
func (vTeam) Edges() []schema.Edge {
	return []schema.Edge{
		edge.From("org", vOrg.Type).Ref("teams").Unique().Required().Field("org_id"),
		edge.To("members", vMember.Type),
		edge.To("tags", vTag.Type),
	}
}

type vMember struct{ schema.Schema }

func (vMember) Fields() []schema.Field { return []schema.Field{field.Int64("team_id")} }
func (vMember) Edges() []schema.Edge {
	return []schema.Edge{
		edge.From("team", vTeam.Type).Ref("members").Unique().Required().Field("team_id"),
		edge.Via("org", "team", "org"),
	}
}

type vTag struct{ schema.Schema }

func (vTag) Edges() []schema.Edge { return []schema.Edge{edge.From("teams", vTeam.Type).Ref("tags")} }

// vSchemas are the Via tests' schemas.
func vSchemas() []schema.Interface { return []schema.Interface{vOrg{}, vTeam{}, vMember{}, vTag{}} }

// A Via is resolved to its target, its uniqueness and the fields that key
// it, hop by hop, and has no storage: it is no edge, and adds no column.
func TestViaResolves(t *testing.T) {
	g, err := Build(loadModel(t, vSchemas()...))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range g.Entities {
		for _, v := range e.Vias {
			got[e.Name+"."+v.Name] = strings.Join([]string{v.Target, v.Through, strings.Join(v.Keys, ","), map[bool]string{true: "one", false: "many"}[v.Unique]}, " ")
		}
		for _, ed := range e.Edges {
			if slices.Contains([]string{"members", "big_teams"}, ed.Name) && e.Name == "vOrg" {
				t.Errorf("%s has the Via %s among its edges", e.Name, ed.Name)
			}
		}
	}
	want := map[string]string{
		"vOrg.members":   "vMember vTeam id,org_id,id,team_id many",
		"vOrg.big_teams": "vTeam  id,org_id many",
		"vMember.org":    "vOrg vTeam team_id,id,org_id,id one",
	}
	if len(got) != len(want) {
		t.Errorf("Vias = %v, want %v", got, want)
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("Via %s = %q, want %q", k, got[k], w)
		}
	}
	if fs := fieldNames(g.Entity("vOrg")); !slices.Equal(fs, []string{"id", "name"}) {
		t.Errorf("vOrg's fields = %v, want [id name]", fs)
	}
	tables, err := Tables(g, velox.SQLite)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(tables)
	if strings.Contains(string(b), "big_teams") || strings.Contains(string(b), `"members"`) {
		t.Errorf("the tables hold a Via: %s", b)
	}
}

// A Via is lowered to Via of an EdgeTo or an EdgeThrough, after the
// entity's edges, and its entity names its schema when the Via has Where.
func TestViaLowers(t *testing.T) {
	g, err := Build(loadModel(t, vSchemas()...))
	if err != nil {
		t.Fatal(err)
	}
	o, err := Lower(g, Config{})
	if err != nil {
		t.Fatal(err)
	}
	descs := map[string]string{}
	schemas := map[string]string{}
	for _, e := range o.Entities {
		schemas[e.Name] = e.Schema
		for _, r := range e.Rels {
			if r.Via {
				descs[e.Name+"."+r.Name] = r.Desc
			}
		}
	}
	want := map[string]string{
		"vOrg.members":   `velox.Via(velox.EdgeThrough[vTeam, vMember]("members", vOrgColID, vTeamColOrgID, vTeamColID, vMemberColTeamID), false)`,
		"vOrg.big_teams": `velox.Via(velox.EdgeTo[vTeam]("big_teams", vOrgColID, vTeamColOrgID), true)`,
		"vMember.org":    `velox.Via(velox.EdgeThrough[vTeam, vOrg]("org", vMemberColTeamID, vTeamColID, vTeamColOrgID, vOrgColID), false)`,
	}
	for k, w := range want {
		if descs[k] != w {
			t.Errorf("%s:\n got %s\nwant %s", k, descs[k], w)
		}
	}
	if schemas["vOrg"] == "" || schemas["vMember"] != "" {
		t.Errorf("Schema of vOrg = %q, of vMember = %q; want vOrg's only", schemas["vOrg"], schemas["vMember"])
	}
	m := PluginModel(g, o)
	for _, e := range m.Entities {
		if e.Name == "vMember" && (len(e.Vias) != 1 || e.Vias[0].Name != "org" || !e.Vias[0].Unique || e.Vias[0].Through != "vTeam") {
			t.Errorf("vMember's plugin Vias = %+v, want org, to one, through vTeam", e.Vias)
		}
	}
}

// TestViaRules: velox-gen refuses a Via that names no edge, goes through a
// many-to-many edge, repeats one edge without Where, or takes a name
// another edge has.
func TestViaRules(t *testing.T) {
	for _, c := range []struct {
		name string
		via  string // vOrg's Via, as JSON of the load model's Edge
		want string
	}{
		{"71 no edge", `{"name":"x","via":["squads"]}`, `edge "x": Via names no edge "squads" of vOrg`},
		{"71 near", `{"name":"x","via":["team"],"where":1}`, `edge "x": Via names no edge "team" of vOrg; did you mean "teams"?`},
		{"71 second", `{"name":"x","via":["teams","member"]}`, `edge "x": Via's second edge "member" is no edge of vTeam, the target of teams; did you mean "members"?`},
		{"72 many-to-many", `{"name":"x","via":["teams","tags"]}`, `edge "x": Via goes through vTeam.tags, a many-to-many edge; a Via goes through edges whose foreign key is on one of their two tables`},
		{"73 no Where", `{"name":"x","via":["teams"]}`, `edge "x": a Via of one edge, teams, without Where is that edge again; narrow it with Where, or use the edge`},
		{"3 an edge's name", `{"name":"teams","via":["teams","members"]}`, `edge "teams": declared twice`},
		{"4 a field's Go name", `{"name":"Name","via":["teams","members"]}`, `edge "Name": its Go name Name is also field "name"'s`},
		{"30 an edge's Go name", `{"name":"Teams","via":["teams","members"]}`, `edge "Teams": its Go name Teams is also edge "teams"'s`},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := loadModel(t, vSchemas()...)
			s := schemaIn(t, m, "vOrg")
			s.Edges = s.Edges[:1]
			var v struct {
				Name  string   `json:"name"`
				Via   []string `json:"via"`
				Where int      `json:"where"`
			}
			if err := json.Unmarshal([]byte(c.via), &v); err != nil {
				t.Fatal(err)
			}
			le := *s.Edges[0]
			le.Name, le.Type, le.TypePkg, le.Via, le.Where = v.Name, "", "", v.Via, v.Where
			s.Edges = append(s.Edges, &le)
			_, err := Build(m)
			want := le.Pos + ": schema vOrg: " + c.want
			if err == nil || err.Error() != want {
				t.Fatalf("got\n%v\nwant\n%s", err, want)
			}
		})
	}
}
