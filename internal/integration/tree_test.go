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

// treeSetup creates the fixture of the recursive Vias, a tree of
// environments of project 1 with an index on parent_id:
//
//	1 r (live)
//	├── 2 a (secret)
//	│   └── 4 aa (live)
//	│       └── 6 aaa (live)
//	└── 3 b
//	    └── 5 ba (live)
//	        └── 7 bab
//
// and two cycles: 8 c1 and 9 c2, each the other's parent, and 10 s, its
// own parent. The "viewer" user does not see environment 2, so neither 4
// nor 6 is below 1 for it, and nothing is above 4.
func treeSetup(t testing.TB, tg target) {
	t.Helper()
	for _, tb := range []string{"deployments", "env_configs", "environments", "projects"} {
		tg.exec(t, "DROP TABLE IF EXISTS "+tb)
	}
	tg.exec(t, "CREATE TABLE projects (id BIGINT PRIMARY KEY, name VARCHAR(64) NOT NULL)")
	tg.exec(t, "CREATE TABLE environments (id BIGINT PRIMARY KEY, name VARCHAR(64) NOT NULL, live BOOLEAN NOT NULL, secret BOOLEAN NOT NULL, project_id BIGINT NOT NULL, parent_id BIGINT)")
	tg.exec(t, "CREATE INDEX environments_parent_id ON environments (parent_id)")
	parent := func(id int64) *int64 { return &id }
	err := tg.db.InsertAll([]tm.Environment{
		{ID: 1, Name: "r", Live: true, ProjectID: 1},
		{ID: 2, Name: "a", Secret: true, ProjectID: 1, ParentID: parent(1)},
		{ID: 3, Name: "b", ProjectID: 1, ParentID: parent(1)},
		{ID: 4, Name: "aa", Live: true, ProjectID: 1, ParentID: parent(2)},
		{ID: 5, Name: "ba", Live: true, ProjectID: 1, ParentID: parent(3)},
		{ID: 6, Name: "aaa", Live: true, ProjectID: 1, ParentID: parent(4)},
		{ID: 7, Name: "bab", ProjectID: 1, ParentID: parent(5)},
		{ID: 8, Name: "c1", ProjectID: 1, ParentID: parent(9)},
		{ID: 9, Name: "c2", ProjectID: 1, ParentID: parent(8)},
		{ID: 10, Name: "s", ProjectID: 1, ParentID: parent(10)},
	}).Exec(ctx)
	if err != nil {
		t.Fatal(err)
	}
}

// envIDs lists the IDs of es.
func envIDs(es []*tm.Environment) []int64 {
	out := []int64{}
	for _, e := range es {
		out = append(out, e.ID)
	}
	return out
}

// treeCase is what a recursive Via reads for one owner, as the reader with
// no policy and as the viewer.
type treeCase struct {
	rel          velox.Rel[tm.Environment, tm.Environment]
	owner        int64
	all, viewing []int64
}

// treeCases are the recursive Vias' rows: a hidden environment cuts the
// walk below it, and above it for ancestors; live_descendants' Where
// leaves out environment 3, but not 5 below it; a cycle reaches its own
// start.
var treeCases = []treeCase{
	{tm.Environments.Descendants, 1, []int64{2, 3, 4, 5, 6, 7}, []int64{3, 5, 7}},
	{tm.Environments.Descendants, 3, []int64{5, 7}, []int64{5, 7}},
	{tm.Environments.Descendants, 6, []int64{}, []int64{}},
	{tm.Environments.Descendants, 8, []int64{8, 9}, []int64{8, 9}},
	{tm.Environments.Descendants, 10, []int64{10}, []int64{10}},
	{tm.Environments.Ancestors, 6, []int64{1, 2, 4}, []int64{4}},
	{tm.Environments.Ancestors, 7, []int64{1, 3, 5}, []int64{1, 3, 5}},
	{tm.Environments.Ancestors, 1, []int64{}, []int64{}},
	{tm.Environments.Ancestors, 9, []int64{8, 9}, []int64{8, 9}},
	{tm.Environments.LiveDescendants, 1, []int64{4, 5, 6}, []int64{5}},
}

// want is c's rows under ctx or the viewer.
func (c treeCase) want(at context.Context) []int64 {
	if at == viewer {
		return c.viewing
	}
	return c.all
}

// edgeOf is the loaded field of rel on e.
func edgeOf(t *testing.T, e *tm.Environment, rel velox.Rel[tm.Environment, tm.Environment]) []*tm.Environment {
	t.Helper()
	var es []*tm.Environment
	var ok bool
	switch rel.I {
	case tm.Environments.Descendants.I:
		es, ok = e.Edges.Descendants.Get()
	case tm.Environments.Ancestors.I:
		es, ok = e.Edges.Ancestors.Get()
	case tm.Environments.LiveDescendants.I:
		es, ok = e.Edges.LiveDescendants.Get()
	}
	if !ok {
		t.Fatalf("environment %d: relation %d is not loaded", e.ID, rel.I)
	}
	return es
}

// treeOwners reads the environments of ids under at, in order of ID.
func treeOwners(t *testing.T, at context.Context, tg target, ids ...int64) []*tm.Environment {
	t.Helper()
	es, err := tg.on(at).Query[tm.Environment]().Where(tm.Environments.ID.In(ids...)).OrderBy(tm.Environments.ID.Asc()).Limit(20).All(at)
	if err != nil {
		t.Fatal(err)
	}
	return es
}

// TestRecursiveViaWith loads the recursive Vias of many owners at once,
// with and without LimitEach: each owner's rows are its own.
func TestRecursiveViaWith(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		treeSetup(t, tg)
		for _, at := range []context.Context{ctx, viewer} {
			for _, rel := range []velox.Rel[tm.Environment, tm.Environment]{tm.Environments.Descendants, tm.Environments.Ancestors, tm.Environments.LiveDescendants} {
				es, err := tg.on(at).Query[tm.Environment]().With(rel).OrderBy(tm.Environments.ID.Asc()).Limit(20).All(at)
				if err != nil {
					t.Fatal(err)
				}
				byID := map[int64][]int64{}
				for _, e := range es {
					byID[e.ID] = envIDs(edgeOf(t, e, rel))
				}
				for _, c := range treeCases {
					if c.rel.I != rel.I {
						continue
					}
					if _, seen := byID[c.owner]; !seen {
						continue // the owner is hidden
					}
					if got := byID[c.owner]; !slices.Equal(got, c.want(at)) {
						t.Errorf("relation %d of %d (viewer %t) = %v, want %v", rel.I, c.owner, at == viewer, got, c.want(at))
					}
				}
			}
			// Each owner's two highest below it.
			es, err := tg.on(at).Query[tm.Environment]().With(tm.Environments.Descendants.OrderBy(tm.Environments.ID.Desc()).LimitEach(2)).
				Where(tm.Environments.ID.In(1, 3, 8)).OrderBy(tm.Environments.ID.Asc()).Limit(20).All(at)
			if err != nil {
				t.Fatal(err)
			}
			var got [][]int64
			for _, e := range es {
				got = append(got, envIDs(edgeOf(t, e, tm.Environments.Descendants)))
			}
			want := [][]int64{{7, 6}, {7, 5}, {9, 8}}
			if at == viewer {
				want[0] = []int64{7, 5}
			}
			wantNested(t, "descendants, two highest", got, want)
		}
	})
}

// TestRecursiveViaOtherPaths reads the recursive Vias through LoadEach,
// CountEach, Has, HasWith, the aggregates and QueryX, as the reader with
// no policy and as the viewer.
func TestRecursiveViaOtherPaths(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		treeSetup(t, tg)
		for _, at := range []context.Context{ctx, viewer} {
			treePaths(t, at, tg)
		}
	})
}

// treePaths checks LoadEach, CountEach, Has, HasWith, the aggregates and
// QueryX under at.
func treePaths(t *testing.T, at context.Context, tg target) {
	for _, c := range treeCases {
		owners := treeOwners(t, at, tg, c.owner)
		if len(owners) == 0 {
			continue
		}
		q := tg.on(at).Query[tm.Environment]().OrderBy(tm.Environments.ID.Asc())
		loaded, err := velox.LoadEach(at, q, c.rel, owners)
		if err != nil {
			t.Fatal(err)
		}
		if got := envIDs(loaded[0]); !slices.Equal(got, c.want(at)) {
			t.Errorf("LoadEach of relation %d of %d (viewer %t) = %v, want %v", c.rel.I, c.owner, at == viewer, got, c.want(at))
		}
		counts, err := velox.CountEach(at, tg.on(at).Query[tm.Environment](), c.rel, owners)
		if err != nil {
			t.Fatal(err)
		}
		if counts[0] != int64(len(c.want(at))) {
			t.Errorf("CountEach of relation %d of %d (viewer %t) = %d, want %d", c.rel.I, c.owner, at == viewer, counts[0], len(c.want(at)))
		}
		n, err := tg.on(at).Query[tm.Environment]().Where(tm.Environments.ID.EQ(c.owner),
			velox.Expr[tm.Environment]("? = ?", c.rel.Count(), len(c.want(at)))).Count(at)
		if err != nil || n != 1 {
			t.Errorf("relation %d of %d (viewer %t): Count() is not %d: %d, %v", c.rel.I, c.owner, at == viewer, len(c.want(at)), n, err)
		}
		has, err := tg.on(at).Query[tm.Environment]().Where(tm.Environments.ID.EQ(c.owner), c.rel.Has()).Count(at)
		if err != nil || (has == 1) != (len(c.want(at)) > 0) {
			t.Errorf("relation %d of %d (viewer %t): Has = %d, %v", c.rel.I, c.owner, at == viewer, has, err)
		}
		var es []*tm.Environment
		switch c.rel.I {
		case tm.Environments.Descendants.I:
			es, err = owners[0].QueryDescendants().OrderBy(tm.Environments.ID.Asc()).Limit(20).All(at)
		case tm.Environments.Ancestors.I:
			es, err = owners[0].QueryAncestors().OrderBy(tm.Environments.ID.Asc()).Limit(20).All(at)
		case tm.Environments.LiveDescendants.I:
			es, err = owners[0].QueryLiveDescendants().OrderBy(tm.Environments.ID.Asc()).Limit(20).All(at)
		}
		if err != nil {
			t.Fatal(err)
		}
		if got := envIDs(es); !slices.Equal(got, c.want(at)) {
			t.Errorf("QueryX of relation %d of %d (viewer %t) = %v, want %v", c.rel.I, c.owner, at == viewer, got, c.want(at))
		}
	}

	// HasWith: who has aaa below, r above, and ba or bab live below.
	envs := func(p velox.Pred[tm.Environment]) []int64 {
		t.Helper()
		es, err := tg.on(at).Query[tm.Environment]().Where(p).OrderBy(tm.Environments.ID.Asc()).Limit(20).All(at)
		if err != nil {
			t.Fatal(err)
		}
		return envIDs(es)
	}
	pick := func(all, viewing []int64) []int64 {
		if at == viewer {
			return viewing
		}
		return all
	}
	wantIDs(t, envs(tm.Environments.Descendants.HasWith(tm.Environments.Name.EQ("aaa"))), pick([]int64{1, 2, 4}, []int64{4}))
	wantIDs(t, envs(tm.Environments.Ancestors.HasWith(tm.Environments.Name.EQ("r"))), pick([]int64{2, 3, 4, 5, 6, 7}, []int64{3, 5, 7}))
	wantIDs(t, envs(tm.Environments.LiveDescendants.HasWith(tm.Environments.Name.EQ("ba"))), []int64{1, 3})
	wantIDs(t, envs(tm.Environments.LiveDescendants.HasWith(tm.Environments.Name.EQ("bab"))), []int64{})
	// A walk inside a walk's conditions: who has, below, one with aaa below.
	wantIDs(t, envs(tm.Environments.Descendants.HasWith(tm.Environments.Descendants.HasWith(tm.Environments.Name.EQ("aaa")))), pick([]int64{1, 2}, []int64{}))
}

// TestRecursiveViaFailsClosed: a Read policy's error fails each read of a
// recursive Via, and Join and edge setters refuse it.
func TestRecursiveViaFailsClosed(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		treeSetup(t, tg)
		owners := treeOwners(t, ctx, tg, 4)
		broken := tm.WithUser(context.Background(), "broken")
		db := tg.pdb
		reads := map[string]error{}
		_, reads["With"] = db.Query[tm.Environment]().With(tm.Environments.Descendants).Limit(20).All(broken)
		_, reads["LoadEach"] = velox.LoadEach(broken, db.Query[tm.Environment](), tm.Environments.Descendants, owners)
		_, reads["CountEach"] = velox.CountEach(broken, db.Query[tm.Environment](), tm.Environments.Ancestors, owners)
		_, reads["Has"] = db.Query[tm.Environment]().Where(tm.Environments.Descendants.Has()).Limit(20).All(broken)
		_, reads["Count"] = db.Query[tm.Environment]().Where(velox.Expr[tm.Environment]("? > 0", tm.Environments.Ancestors.Count())).Limit(20).All(broken)
		mine, err := db.Query[tm.Environment]().Where(tm.Environments.ID.EQ(4)).Limit(1).All(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, reads["QueryX"] = mine[0].QueryDescendants().Limit(20).All(broken)
		for path, err := range reads {
			if !errors.Is(err, schema.ErrBrokenRead) {
				t.Errorf("%s under a failing policy: %v, want ErrBrokenRead", path, err)
			}
		}
		_, err = tg.db.Query[tm.Environment]().Join(tm.Environments.Ancestors).Limit(20).All(ctx)
		if err == nil || !strings.Contains(err.Error(), "to-many relation") {
			t.Errorf("Join of a recursive Via: %v, want a refusal", err)
		}
		//velox:handle-ok the refusal under test
		_, err = tg.db.Update[tm.Environment]().Set(tm.Environments.Descendants.Add(5)).Where(tm.Environments.ID.EQ(1)).Exec(ctx)
		if err == nil || !strings.Contains(err.Error(), "Via edge") {
			t.Errorf("a recursive Via's edge setter: %v, want a refusal", err)
		}
	})
}

// treeFilter hides environment 3 from every statement.
func treeFilter(_ context.Context, _ *velox.DB, fe velox.FilterEntity, _ velox.Op) (velox.Predicate, error) {
	if fe.Name() != "Environment" {
		return velox.Allow(), nil
	}
	return velox.FieldNEQ("id", 3), nil
}

// TestRecursiveViaFilter: a WithFilter filter applies to every step, so
// environment 3, which it hides, hides 5 and 7 below it, on each path.
func TestRecursiveViaFilter(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		treeSetup(t, tg)
		es, err := tg.db.Query[tm.Environment]().With(tm.Environments.Descendants).Where(tm.Environments.ID.EQ(1)).Limit(1).All(ctx)
		if err != nil {
			t.Fatal(err)
		}
		wantIDs(t, envIDs(edgeOf(t, es[0], tm.Environments.Descendants)), []int64{2, 4, 6})
		below, err := es[0].QueryDescendants().OrderBy(tm.Environments.ID.Asc()).Limit(20).All(ctx)
		if err != nil {
			t.Fatal(err)
		}
		wantIDs(t, envIDs(below), []int64{2, 4, 6})
		has, err := tg.db.Query[tm.Environment]().Where(tm.Environments.Descendants.HasWith(tm.Environments.Name.EQ("bab"))).Limit(20).All(ctx)
		if err != nil {
			t.Fatal(err)
		}
		wantIDs(t, envIDs(has), []int64{5})
		above := treeOwners(t, ctx, tg, 7)
		counts, err := velox.CountEach(ctx, tg.db.Query[tm.Environment](), tm.Environments.Ancestors, above)
		if err != nil || !slices.Equal(counts, []int64{1}) {
			t.Errorf("environment 7's ancestors: %v, %v, want 5 alone", counts, err)
		}
	}, velox.WithFilter(treeFilter))
}

// TestRecursiveViaPagingAndCap pages environments by how many are below
// each, which After reads for its row's key, and caps a recursive With by
// the owner query's MaxRows, as a plain With is.
func TestRecursiveViaPagingAndCap(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		treeSetup(t, tg)
		q := tg.pdb.Query[tm.Environment]().OrderBy(tm.Environments.Descendants.Count().Desc(), tm.Environments.ID.Asc())
		var got []int64
		page, err := q.Limit(3).All(viewer)
		for ; err == nil && len(page) > 0; page, err = q.After(page[len(page)-1]).Limit(3).All(viewer) {
			got = append(got, envIDs(page)...)
		}
		if err != nil {
			t.Fatal(err)
		}
		// Below each, for the viewer: 1 has 3; 3, 8 and 9 have 2; 4, 5
		// and 10 have 1; 6 and 7, none.
		wantIDs(t, got, []int64{1, 3, 8, 9, 4, 5, 10, 6, 7})
		_, err = tg.db.Query[tm.Environment]().With(tm.Environments.Descendants).Where(tm.Environments.ID.EQ(1)).Limit(1).MaxRows(5).All(ctx)
		if !errors.Is(err, velox.ErrTooManyRows) {
			t.Errorf("With of 6 rows under MaxRows(5): %v, want ErrTooManyRows", err)
		}
	})
}
