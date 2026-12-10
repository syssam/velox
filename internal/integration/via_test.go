package integration

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/syssam/velox"
	tm "github.com/syssam/velox/internal/testmodel"
	"github.com/syssam/velox/internal/testmodel/schema"
)

// viaSetup creates the fixture of edge.Via: projects 1 and 2; environments
// 1 (project 1, live), 2 (project 1, secret) and 3 (project 2, live), with
// configs 1 "eu", 2 "us" and 3 "ap", and 4 and 5 (project 2), the children
// of 2 and 3; deployments 1 (environment 1, ok), 2
// (environment 1, hidden), 3 (environment 2, ok) and 4 (environment 3,
// ok). The "viewer" user sees neither environment 2 nor deployment 2.
func viaSetup(t *testing.T, tg target) {
	t.Helper()
	for _, tb := range []string{"deployments", "env_configs", "environments", "projects"} {
		tg.exec(t, "DROP TABLE IF EXISTS "+tb)
	}
	tg.exec(t, "CREATE TABLE projects (id BIGINT PRIMARY KEY, name VARCHAR(64) NOT NULL)")
	tg.exec(t, "CREATE TABLE environments (id BIGINT PRIMARY KEY, name VARCHAR(64) NOT NULL, live BOOLEAN NOT NULL, secret BOOLEAN NOT NULL, project_id BIGINT NOT NULL, parent_id BIGINT)")
	tg.exec(t, "CREATE TABLE env_configs (id BIGINT PRIMARY KEY, region VARCHAR(64) NOT NULL, environment_id BIGINT NOT NULL UNIQUE)")
	tg.exec(t, "CREATE TABLE deployments (id BIGINT PRIMARY KEY, version VARCHAR(64) NOT NULL, ok BOOLEAN NOT NULL, hidden BOOLEAN NOT NULL, environment_id BIGINT NOT NULL)")
	err := tg.db.InsertAll([]tm.Project{{ID: 1, Name: "a"}, {ID: 2, Name: "b"}}).Exec(ctx)
	if err == nil {
		err = tg.db.InsertAll([]tm.Environment{
			{ID: 1, Name: "e1", Live: true, ProjectID: 1},
			{ID: 2, Name: "e2", Secret: true, ProjectID: 1},
			{ID: 3, Name: "e3", Live: true, ProjectID: 2},
			{ID: 4, Name: "e4", ProjectID: 2, ParentID: new(int64(2))},
			{ID: 5, Name: "e5", ProjectID: 2, ParentID: new(int64(3))},
		}).Exec(ctx)
	}
	if err == nil {
		err = tg.db.InsertAll([]tm.EnvConfig{{ID: 1, Region: "eu", EnvironmentID: 1}, {ID: 2, Region: "us", EnvironmentID: 2}, {ID: 3, Region: "ap", EnvironmentID: 3}}).Exec(ctx)
	}
	if err == nil {
		err = tg.db.InsertAll([]tm.Deployment{
			{ID: 1, Version: "v1", Ok: true, EnvironmentID: 1},
			{ID: 2, Version: "v2", Hidden: true, EnvironmentID: 1},
			{ID: 3, Version: "v3", Ok: true, EnvironmentID: 2},
			{ID: 4, Version: "v4", Ok: true, EnvironmentID: 3},
		}).Exec(ctx)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// viewer is a context of the "viewer" user, under the policies.
var viewer = tm.WithUser(context.Background(), "viewer")

// depIDs lists the IDs of ds.
func depIDs(ds []*tm.Deployment) []int64 {
	out := []int64{}
	for _, d := range ds {
		out = append(out, d.ID)
	}
	return out
}

// projectDeps loads rel of projects 1 and 2 under c, and returns each one's
// deployments' IDs.
func projectDeps(t *testing.T, c context.Context, tg target, rel velox.Rel[tm.Project, tm.Deployment]) [][]int64 {
	t.Helper()
	ps, err := tg.on(c).Query[tm.Project]().With(rel).OrderBy(tm.Projects.ID.Asc()).Limit(10).All(c)
	if err != nil {
		t.Fatal(err)
	}
	var out [][]int64
	for _, p := range ps {
		var ds []*tm.Deployment
		var ok bool
		switch rel.I {
		case tm.Projects.Deployments.I:
			ds, ok = p.Edges.Deployments.Get()
		case tm.Projects.GoodDeployments.I:
			ds, ok = p.Edges.GoodDeployments.Get()
		}
		if !ok {
			t.Fatalf("project %d: the relation is not loaded", p.ID)
		}
		out = append(out, depIDs(ds))
	}
	return out
}

func wantNested(t *testing.T, what string, got, want [][]int64) {
	t.Helper()
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

// TestViaWith loads Vias of two edges, to many and to one, and of one edge
// with Where: the middle entity's and the target's Read policies apply,
// and so does the Via's Where.
func TestViaWith(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		viaSetup(t, tg)
		wantNested(t, "deployments", projectDeps(t, ctx, tg, tm.Projects.Deployments), [][]int64{{1, 2, 3}, {4}})
		wantNested(t, "deployments as viewer", projectDeps(t, viewer, tg, tm.Projects.Deployments), [][]int64{{1}, {4}})
		wantNested(t, "good deployments", projectDeps(t, ctx, tg, tm.Projects.GoodDeployments), [][]int64{{1, 3}, {4}})
		wantNested(t, "good deployments as viewer", projectDeps(t, viewer, tg, tm.Projects.GoodDeployments), [][]int64{{1}, {4}})
		wantNested(t, "deployments, latest of each", projectDeps(t, ctx, tg, tm.Projects.Deployments.OrderBy(tm.Deployments.ID.Desc()).LimitEach(1)), [][]int64{{3}, {4}})
		wantNested(t, "deployments, latest of each, as viewer", projectDeps(t, viewer, tg, tm.Projects.Deployments.OrderBy(tm.Deployments.ID.Desc()).LimitEach(1)), [][]int64{{1}, {4}})
		wantNested(t, "good deployments, latest of each", projectDeps(t, ctx, tg, tm.Projects.GoodDeployments.OrderBy(tm.Deployments.ID.Desc()).LimitEach(1)), [][]int64{{3}, {4}})

		ps, err := tg.db.Query[tm.Project]().With(tm.Projects.LiveEnvironments).With(tm.Projects.Configs).OrderBy(tm.Projects.ID.Asc()).Limit(10).All(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var live, configs []string
		for _, p := range ps {
			es, _ := p.Edges.LiveEnvironments.Get()
			for _, e := range es {
				live = append(live, e.Name)
			}
			cs, _ := p.Edges.Configs.Get()
			for _, c := range cs {
				configs = append(configs, c.Region)
			}
		}
		wantStrings(t, live, []string{"e1", "e3"})
		wantStrings(t, configs, []string{"eu", "us", "ap"})

		// To one: each deployment's project and config, through its
		// environment; deployment 3's environment is secret to the viewer.
		for _, c := range []context.Context{ctx, viewer} {
			ds, err := tg.on(c).Query[tm.Deployment]().With(tm.Deployments.Project).With(tm.Deployments.Config).With(tm.Deployments.LiveEnvironment).
				OrderBy(tm.Deployments.ID.Asc()).Limit(10).All(c)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, d := range ds {
				p, ok := d.Edges.Project.Get()
				cfg, _ := d.Edges.Config.Get()
				le, _ := d.Edges.LiveEnvironment.Get()
				s := "-"
				if p != nil {
					s = p.Name
				}
				if cfg != nil {
					s += "/" + cfg.Region
				}
				if le != nil {
					s += "/" + le.Name
				}
				if !ok {
					s = "not loaded"
				}
				got = append(got, s)
			}
			want := []string{"a/eu/e1", "a/eu/e1", "a/us", "b/ap/e3"}
			if c == viewer {
				// Deployment 2 is hidden; 3's environment is secret.
				want = []string{"a/eu/e1", "-", "b/ap/e3"}
			}
			wantStrings(t, got, want)
		}
	})
}

// TestViaOtherPaths reads Vias through the other paths a relation has:
// LoadEach and CountEach, Has and HasWith, the relation's aggregates, Join,
// an entity's QueryX, and the Vias whose middle entity is the target's
// owner.
func TestViaOtherPaths(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		viaSetup(t, tg)
		for _, c := range []context.Context{ctx, viewer} {
			viaPaths(c, t, tg)
		}
		viaJoins(t, tg)
		viaOwners(t, tg)
	})
}

// viaPaths checks LoadEach, CountEach, Has, HasWith, the aggregates and
// QueryX under c.
func viaPaths(c context.Context, t *testing.T, tg target) {
	name := map[context.Context]string{ctx: "", viewer: " as viewer"}[c]
	pick := func(m map[context.Context][]int64) []int64 { return m[c] }
	owners, err := tg.on(c).Query[tm.Project]().OrderBy(tm.Projects.ID.Asc()).Limit(10).All(c)
	if err != nil {
		t.Fatal(err)
	}
	dq := tg.on(c).Query[tm.Deployment]().OrderBy(tm.Deployments.ID.Asc())
	loaded, err := velox.LoadEach(c, dq, tm.Projects.GoodDeployments, owners)
	if err != nil {
		t.Fatal(err)
	}
	wantNested(t, "LoadEach"+name, [][]int64{depIDs(loaded[0]), depIDs(loaded[1])},
		map[context.Context][][]int64{ctx: {{1, 3}, {4}}, viewer: {{1}, {4}}}[c])
	for _, k := range []struct {
		rel  velox.Rel[tm.Project, tm.Deployment]
		want []int64
	}{
		{tm.Projects.Deployments, pick(map[context.Context][]int64{ctx: {3, 1}, viewer: {1, 1}})},
		{tm.Projects.GoodDeployments, pick(map[context.Context][]int64{ctx: {2, 1}, viewer: {1, 1}})},
	} {
		counts, err := velox.CountEach(c, tg.on(c).Query[tm.Deployment](), k.rel, owners)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(counts, k.want) {
			t.Errorf("CountEach of relation %d%s = %v, want %v", k.rel.I, name, counts, k.want)
		}
	}

	// Has and HasWith: deployment 2 is hidden from the viewer, and not
	// ok, so no project has it as a good deployment.
	projects := func(p velox.Pred[tm.Project]) []int64 {
		t.Helper()
		ps, err := tg.on(c).Query[tm.Project]().Where(p).OrderBy(tm.Projects.ID.Asc()).Limit(10).All(c)
		if err != nil {
			t.Fatal(err)
		}
		out := []int64{}
		for _, p := range ps {
			out = append(out, p.ID)
		}
		return out
	}
	wantIDs(t, projects(tm.Projects.Deployments.HasWith(tm.Deployments.Version.EQ("v2"))), pick(map[context.Context][]int64{ctx: {1}, viewer: {}}))
	wantIDs(t, projects(tm.Projects.Deployments.HasWith(tm.Deployments.Version.EQ("v3"))), pick(map[context.Context][]int64{ctx: {1}, viewer: {}}))
	wantIDs(t, projects(tm.Projects.GoodDeployments.HasWith(tm.Deployments.Version.EQ("v2"))), []int64{})
	wantIDs(t, projects(tm.Projects.LiveEnvironments.HasWith(tm.Environments.Name.EQ("e2"))), []int64{})
	wantIDs(t, projects(tm.Projects.LiveEnvironments.Has()), []int64{1, 2})

	// The aggregates count what a load reads.
	for _, k := range []struct {
		what string
		term velox.Term[tm.Project]
		want []int64 // project 1's and 2's
	}{
		{"deployments", tm.Projects.Deployments.Count(), pick(map[context.Context][]int64{ctx: {3, 1}, viewer: {1, 1}})},
		{"good deployments", tm.Projects.GoodDeployments.Count(), pick(map[context.Context][]int64{ctx: {2, 1}, viewer: {1, 1}})},
		{"live environments", tm.Projects.LiveEnvironments.Count(), []int64{1, 1}},
		{"configs", tm.Projects.Configs.Count(), pick(map[context.Context][]int64{ctx: {2, 1}, viewer: {1, 1}})},
	} {
		for i, n := range k.want {
			got := projects(velox.And(tm.Projects.ID.EQ(int64(i+1)), velox.Expr[tm.Project]("? = ?", k.term, n)))
			if len(got) != 1 {
				t.Errorf("project %d's count of %s%s is not %d", i+1, k.what, name, n)
			}
		}
	}

	// QueryX reads the Via of one entity.
	ds, err := owners[0].QueryDeployments().OrderBy(tm.Deployments.ID.Asc()).Limit(10).All(c)
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, depIDs(ds), pick(map[context.Context][]int64{ctx: {1, 2, 3}, viewer: {1}}))
	ds, err = owners[0].QueryGoodDeployments().OrderBy(tm.Deployments.ID.Asc()).Limit(10).All(c)
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, depIDs(ds), pick(map[context.Context][]int64{ctx: {1, 3}, viewer: {1}}))
	es, err := owners[0].QueryLiveEnvironments().Limit(10).All(c)
	if err != nil || len(es) != 1 || es[0].Name != "e1" {
		t.Errorf("QueryLiveEnvironments%s = %v, %v, want e1", name, es, err)
	}
}

// viaJoins checks that Join reads a Via of one to-one edge with its Where
// in the ON clause, and refuses a Via of two.
func viaJoins(t *testing.T, tg target) {
	// Deployment 3's environment is not live.
	ds, err := tg.db.Query[tm.Deployment]().Join(tm.Deployments.LiveEnvironment).OrderBy(tm.Deployments.ID.Asc()).Limit(10).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, depIDs(ds), []int64{1, 2, 4})
	ds, err = tg.db.Query[tm.Deployment]().LeftJoin(tm.Deployments.LiveEnvironment).OrderBy(tm.Deployments.ID.Asc()).Limit(10).All(ctx)
	if err != nil || len(ds) != 4 {
		t.Fatalf("LeftJoin = %v, %v, want 4 deployments", ds, err)
	}
	if e, ok := ds[2].Edges.LiveEnvironment.Get(); !ok || e != nil {
		t.Errorf("deployment 3's live environment = %v, %v, want none, loaded", e, ok)
	}
	_, err = tg.db.Query[tm.Deployment]().Join(tm.Deployments.Project).Limit(10).All(ctx)
	if err == nil || !strings.Contains(err.Error(), "Via through another entity") {
		t.Errorf("Join of a Via of two edges: %v, want a refusal", err)
	}
}

// viaOwners checks the Vias whose middle entity owns the target: an
// environment's siblings, through its project, and a config's project,
// through its environment, which is secret to the viewer for config 2.
func viaOwners(t *testing.T, tg target) {
	for c, want := range map[context.Context][]string{ctx: {"e1", "e2"}, viewer: {"e1"}} {
		es, err := tg.on(c).Query[tm.Environment]().Where(tm.Environments.ID.EQ(1)).With(tm.Environments.Siblings).Limit(1).All(c)
		if err != nil {
			t.Fatal(err)
		}
		sibs, _ := es[0].Edges.Siblings.Get()
		var got []string
		for _, s := range sibs {
			got = append(got, s.Name)
		}
		wantStrings(t, got, want)
	}
	for c, want := range map[context.Context]bool{ctx: true, viewer: false} {
		cs, err := tg.on(c).Query[tm.EnvConfig]().Where(tm.EnvConfigs.ID.EQ(2)).With(tm.EnvConfigs.Project).Limit(1).All(c)
		if err != nil {
			t.Fatal(err)
		}
		if p, _ := cs[0].Edges.Project.Get(); (p != nil) != want {
			t.Errorf("config 2's project = %v, want one: %v", p, want)
		}
	}
}

// TestViaRefusesWrites: no edge setter writes a Via.
func TestViaRefusesWrites(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		viaSetup(t, tg)
		//velox:handle-ok the refusals under test
		for _, set := range []velox.Setter[tm.Project]{
			tm.Projects.Deployments.Add(1), tm.Projects.LiveEnvironments.Remove(1), tm.Projects.GoodDeployments.Clear(),
		} {
			_, err := tg.db.Update[tm.Project]().Set(set).Where(tm.Projects.ID.EQ(1)).Exec(ctx)
			if err == nil || !strings.Contains(err.Error(), "Via edge") {
				t.Errorf("a Via's edge setter: %v, want a refusal", err)
			}
		}
		//velox:handle-ok the refusal under test
		_, err := tg.db.Update[tm.Deployment]().Set(tm.Deployments.LiveEnvironment.Set(3)).Where(tm.Deployments.ID.EQ(1)).Exec(ctx)
		if err == nil || !strings.Contains(err.Error(), "Via edge") {
			t.Errorf("a Via's Set: %v, want a refusal", err)
		}
	})
}

// TestViaSameEntity reads a Via whose middle entity is its target:
// project 1's child environments go through environment 2, which is secret
// to the viewer, so the viewer sees none, though environment 4 is not
// secret itself.
func TestViaSameEntity(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		viaSetup(t, tg)
		for _, k := range []struct {
			c      context.Context
			want   []string // project 1's and 2's
			counts []int64
			has    []int64
		}{
			{ctx, []string{"e4", "e5"}, []int64{1, 1}, []int64{1, 2}},
			{viewer, []string{"", "e5"}, []int64{0, 1}, []int64{2}},
		} {
			ps, err := tg.on(k.c).Query[tm.Project]().With(tm.Projects.ChildEnvironments.OrderBy(tm.Environments.ID.Asc()).LimitEach(5)).
				OrderBy(tm.Projects.ID.Asc()).Limit(10).All(k.c)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, p := range ps {
				es, _ := p.Edges.ChildEnvironments.Get()
				var names []string
				for _, e := range es {
					names = append(names, e.Name)
				}
				got = append(got, strings.Join(names, ","))
			}
			wantStrings(t, got, k.want)
			ps, err = tg.on(k.c).Query[tm.Project]().With(tm.Projects.ChildEnvironments).OrderBy(tm.Projects.ID.Asc()).Limit(10).All(k.c)
			if err != nil {
				t.Fatal(err)
			}
			es, _ := ps[0].Edges.ChildEnvironments.Get()
			if (len(es) == 1) != (k.c == ctx) {
				t.Errorf("project 1's child environments without LimitEach = %v", es)
			}
			counts, err := velox.CountEach(k.c, tg.on(k.c).Query[tm.Environment](), tm.Projects.ChildEnvironments, ps)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(counts, k.counts) {
				t.Errorf("CountEach = %v, want %v", counts, k.counts)
			}
			has, err := tg.on(k.c).Query[tm.Project]().Where(tm.Projects.ChildEnvironments.Has()).OrderBy(tm.Projects.ID.Asc()).Limit(10).All(k.c)
			if err != nil {
				t.Fatal(err)
			}
			ids := []int64{}
			for _, p := range has {
				ids = append(ids, p.ID)
			}
			wantIDs(t, ids, k.has)
			n, err := tg.on(k.c).Query[tm.Project]().Where(velox.Expr[tm.Project]("? = ?", tm.Projects.ChildEnvironments.Count(), 1)).Count(k.c)
			if err != nil || n != len(k.has) {
				t.Errorf("projects with one child environment: %d, %v, want %d", n, err, len(k.has))
			}
			cs, err := ps[0].QueryChildEnvironments().Limit(10).All(k.c)
			if err != nil || (len(cs) == 1) != (k.c == ctx) {
				t.Errorf("project 1's QueryChildEnvironments = %v, %v", cs, err)
			}
		}
	})
}

// TestViaMiddlePolicyFails: a Read policy of the middle entity that fails
// fails every read through the Via, Has, CountEach and LoadEach, with its
// error, though the target's policy allows the read.
func TestViaMiddlePolicyFails(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		viaSetup(t, tg)
		broken := tm.WithUser(context.Background(), "broken")
		db := tg.on(broken)
		_, err := db.Query[tm.Project]().Where(tm.Projects.Deployments.Has()).Limit(10).All(broken)
		if !errors.Is(err, schema.ErrBrokenRead) {
			t.Errorf("Has() through a failing middle policy = %v, want %v", err, schema.ErrBrokenRead)
		}
		owners := []*tm.Project{{ID: 1}, {ID: 2}}
		_, err = velox.CountEach(broken, db.Query[tm.Deployment](), tm.Projects.Deployments, owners)
		if !errors.Is(err, schema.ErrBrokenRead) {
			t.Errorf("CountEach() through a failing middle policy = %v, want %v", err, schema.ErrBrokenRead)
		}
		_, err = velox.LoadEach(broken, db.Query[tm.Deployment]().OrderBy(tm.Deployments.ID.Asc()), tm.Projects.Deployments, owners)
		if !errors.Is(err, schema.ErrBrokenRead) {
			t.Errorf("LoadEach() through a failing middle policy = %v, want %v", err, schema.ErrBrokenRead)
		}
	})
}
