package main

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/syssam/velox"
	"github.com/syssam/velox/examples/graphql/veloxgen"
	"github.com/syssam/velox/examples/graphql/veloxschema"
)

// nested is the request the benchmark serves: users, each with a page of its
// posts and their count, each post with its author and a page of its tags.
// Four levels, and with batching one statement for each of them, however many
// users the first argument asks for (the posts' count is the fifth).
const nested = `query ($n: Int) {
  users(first: $n) {
    edges { node { name posts(first: 10) { totalCount edges { node {
      title author { name } tags(first: 5) { edges { node { name } } }
    } } } } }
  }
}`

// The shape of the benchmark's data: a user has benchPosts posts under acme,
// more than the page's ten, and each post has benchTags of the benchTags tags.
const (
	benchUsers = 50
	benchPosts = 12
	benchTags  = 6
)

// nestedAllocsBudget is the most allocations one nested request may make at
// n = 50 under gqlgen v0.17.86, through testing.AllocsPerRun: the measured
// figure plus 10%, because gqlgen resolves sibling fields in goroutines and
// the count jitters by a few allocations from run to run (plan 4, ruling 17).
// Measured on 2026-10-22 on darwin/arm64 (Apple M3 Max), go test -bench
// Nested -benchmem, three runs (load average 5 to 6): at n=50, 5 statements
// and 158525, 158397 and 158460 allocations for 3550 nodes (44.6 per node);
// at n=10, 5 statements and 32041, 32037 and 32041 for 710 nodes (45.1 per
// node). Remeasured the same way after the final review's fixes, which key
// each batch by its edge and keep its arguments (load average about 40): at
// n=50, 5 statements and 159615, 159756 and 159653 allocations (45.0 per
// node); at n=10, 5 statements and 32265, 32259 and 32252. The budget is the
// largest, 159756, plus 10%, rounded up.
// The same request before the edges were batched, at cafc372, the commit
// before plan 4's Task 5: 221 statements at n=10 and 1101 at n=50, which
// grew with the users, and 197807, 197889 and 197783 allocations at n=50.
// Batching makes the statements flat and takes 19% off the allocations.
const nestedAllocsBudget = 175800

// pinnedGqlgen is the gqlgen version the allocation budget was measured under;
// scripts/gqlgen-latest.sh runs the tests under a newer one, where the
// allocations are gqlgen's to change, and the check is skipped.
const pinnedGqlgen = "v0.17.86"

// seedBench inserts users users (named U1…), posts posts of each under acme,
// and tags tags (named T1…), and links every post to every tag.
func seedBench(t testing.TB, db *velox.DB, users, posts, tags int) {
	t.Helper()
	ctx := t.Context()
	us := make([]veloxgen.User, users)
	for i := range us {
		us[i] = veloxgen.User{ID: int64(i + 1), Name: fmt.Sprintf("U%d", i+1), Email: "u@example.com", Role: veloxgen.UserRoleMember,
			JoinedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), PasswordHash: "x"}
	}
	ps := make([]veloxgen.Post, 0, users*posts)
	for u := range users {
		for p := range posts {
			ps = append(ps, veloxgen.Post{ID: int64(u*posts + p + 1), AuthorID: int64(u + 1), Title: fmt.Sprintf("P%d-%d", u+1, p+1),
				Status: veloxgen.PostStatusPublished, Views: int64(p)})
		}
	}
	ts := make([]veloxgen.Tag, tags)
	for i := range ts {
		ts[i] = veloxgen.Tag{ID: int64(i + 1), Name: fmt.Sprintf("T%d", i+1), Rank: int8(i + 1)}
	}
	links := make([]veloxgen.PostTag, 0, len(ps)*tags)
	for _, p := range ps {
		for _, tg := range ts {
			links = append(links, veloxgen.PostTag{PostID: p.ID, TagID: tg.ID})
		}
	}
	for _, step := range []struct {
		name string
		do   func() error
	}{
		{"users", func() error { return db.InsertAll(us).Exec(ctx) }},
		{"posts", func() error { return db.InsertAll(ps).Exec(veloxschema.OrgKey.With(ctx, acme)) }},
		{"tags", func() error { return db.InsertAll(ts).Exec(ctx) }},
		{"links", func() error { return db.InsertAll(links).Exec(veloxschema.OrgKey.With(ctx, acme)) }},
	} {
		if err := step.do(); err != nil {
			t.Fatalf("seeding %s: %v", step.name, err)
		}
	}
}

// benchHandler is the example's endpoint on a database seeded for the
// benchmark, and the counter of the statements it sends. The handler is
// called directly: no network.
func benchHandler(t testing.TB, serve func(*velox.DB) http.Handler) (http.Handler, *atomic.Int64) {
	t.Helper()
	sqlDB, err := sql.Open("sqlite", sqliteDSN(filepath.Join(t.TempDir(), "graphql.db")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	var stmts atomic.Int64
	var counting atomic.Bool
	db, err := open(t.Context(), sqlDB, velox.WithAround(func(ctx context.Context, st *velox.Statement, next func(context.Context) error) error {
		if counting.Load() {
			stmts.Add(1)
		}
		return next(ctx)
	}))
	if err != nil {
		t.Fatal(err)
	}
	seedBench(t, db, benchUsers, benchPosts, benchTags)
	counting.Store(true)
	return orgFromHeader(serve(db)), &stmts
}

// serveNested sends nested with n users to h and returns the response's body.
func serveNested(tb testing.TB, h http.Handler, n int) []byte {
	body, err := json.Marshal(map[string]any{"query": nested, "variables": map[string]any{"n": n}})
	if err != nil {
		tb.Fatal(err)
	}
	req := httptest.NewRequestWithContext(tb.Context(), http.MethodPost, "/graphql", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Org-ID", "1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		tb.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	return rec.Body.Bytes()
}

// countNodes is the number of nodes in a response: the objects that have a
// name or a title, which are the users, the posts, their authors and their
// tags. It fails the test on a response with errors.
func countNodes(tb testing.TB, resp []byte) int {
	tb.Helper()
	var doc struct {
		Data   any   `json:"data"`
		Errors []any `json:"errors"`
	}
	if err := json.Unmarshal(resp, &doc); err != nil || len(doc.Errors) > 0 {
		tb.Fatalf("response: %v, errors %v\n%s", err, doc.Errors, resp)
	}
	var walk func(v any) int
	walk = func(v any) int {
		n := 0
		switch v := v.(type) {
		case map[string]any:
			_, name := v["name"]
			_, title := v["title"]
			if name || title {
				n++
			}
			for _, c := range v {
				n += walk(c)
			}
		case []any:
			for _, c := range v {
				n += walk(c)
			}
		}
		return n
	}
	return walk(doc.Data)
}

// benchServers are the two servers the nested request is measured on: the
// example's, hardened, and minimalServer, with no extension
// (decision 0173), which must send the same statements.
var benchServers = []struct {
	name  string
	serve func(*velox.DB) http.Handler
}{
	{"setup", func(db *velox.DB) http.Handler { return server(db) }},
	{"nosetup", minimalServer},
}

// BenchmarkNestedRequest serves nested at 10 and at 50 users, through each
// of benchServers. stmts/op is the statements a request sends, which must
// not grow with the users, and nodes/op the nodes the response holds, which
// the allocations follow.
func BenchmarkNestedRequest(b *testing.B) {
	for _, s := range benchServers {
		h, stmts := benchHandler(b, s.serve)
		for _, n := range []int{10, 50} {
			b.Run(fmt.Sprintf("%s/n=%d", s.name, n), func(b *testing.B) {
				nodes := countNodes(b, serveNested(b, h, n))
				stmts.Store(0)
				b.ReportAllocs()
				for b.Loop() {
					serveNested(b, h, n)
				}
				b.ReportMetric(float64(stmts.Load())/float64(b.N), "stmts/op")
				b.ReportMetric(float64(nodes), "nodes/op")
			})
		}
	}
}

// TestNestedRequestBudget is the benchmark's target as a test, for each of
// benchServers: the statements of a nested request do not grow with its
// parents, the server with no setup sends as many as the one with, and its
// allocations grow with its rows and not with its parents.
func TestNestedRequestBudget(t *testing.T) {
	for _, s := range benchServers {
		t.Run(s.name, func(t *testing.T) { nestedBudget(t, s.serve) })
	}
}

// nestedBudget is TestNestedRequestBudget of the server serve makes.
func nestedBudget(t *testing.T, serve func(*velox.DB) http.Handler) {
	h, stmts := benchHandler(t, serve)
	type measure struct {
		stmts  int64
		nodes  int
		allocs float64
	}
	run := func(n int) measure {
		nodes := countNodes(t, serveNested(t, h, n))
		stmts.Store(0)
		serveNested(t, h, n)
		sent := stmts.Load()
		return measure{sent, nodes, testing.AllocsPerRun(20, func() { serveNested(t, h, n) })}
	}
	small, large := run(10), run(50)
	t.Logf("n=10: %d statements, %d nodes, %.0f allocs (%.2f per node)", small.stmts, small.nodes, small.allocs, small.allocs/float64(small.nodes))
	t.Logf("n=50: %d statements, %d nodes, %.0f allocs (%.2f per node)", large.stmts, large.nodes, large.allocs, large.allocs/float64(large.nodes))

	// users, the posts' page, the posts' count, the authors, the tags' page.
	const want = 5
	if small.stmts != want || large.stmts != want {
		t.Errorf("statements: %d at n=10 and %d at n=50, want %d at both, flat in the parents", small.stmts, large.stmts, want)
	}
	perSmall, perLarge := small.allocs/float64(small.nodes), large.allocs/float64(large.nodes)
	if perLarge > 1.1*perSmall {
		t.Errorf("allocations per node grew with the parents: %.2f at n=10, %.2f at n=50", perSmall, perLarge)
	}
	if !pinnedGqlgenBuilt() {
		t.Skipf("the allocation budget is for gqlgen %s only", pinnedGqlgen)
	}
	if large.allocs > nestedAllocsBudget {
		t.Errorf("a request at n=50 made %.0f allocations, over the budget of %d", large.allocs, nestedAllocsBudget)
	}
}

// budgetMutation is the request TestMutationBudget serves: an update of label
// 1's rank, the resolver's UPDATE alone (updatePost checks its author first,
// a statement more). Every run sends the same statements: an UPDATE to an
// unchanged value is still sent.
const budgetMutation = `mutation { updateLabel(id: "` + label1 + `", input: {rank: 9}) { rank } }`

// mutationStmts is the number of statements budgetMutation sends, as
// velox.WithAround counts them, which does not see SAVEPOINT or RELEASE.
// mutationAllocsBudget is the most allocations it may make under gqlgen
// v0.17.86, through testing.AllocsPerRun: until 2026-11-25 the measured
// figure plus 10%, rounded up to a multiple of 10; since, the highest
// measured figure.
// Measured on 2026-10-28 on darwin/arm64 (Apple M3 Max), go test -run
// TestMutationBudget -v, three runs each: before the savepoint per mutation
// (G45), at 5392eb6, 2 statements (the UPDATE and the read of the result),
// 0 savepoint statements and 476 allocations in each run; after it, 2
// statements, 2 savepoint statements and 498 allocations in each run. The
// budget is 498 plus 10%, 548, rounded up to 550. The counting wrapper hides
// the SQLite conn's optional interfaces (NamedValueChecker, SessionResetter,
// Validator), so the figures are the wrapped path's, not the bare driver's.
// On 2026-11-03 the request became updateLabel's, once updatePost checked its
// author: 2 statements, 2 savepoint statements and 472 allocations; the
// budget stays. On 2026-11-06 the resolver wrote the update itself, from the
// input's Setters: an UPDATE of columns alone is one statement, atomic by
// itself, so it runs in no savepoint of its own: 2 statements, 0 savepoint
// statements and 440 allocations. On 2026-11-07 the resolver's update
// became UpdateQuery.One, which reads the row's key first: 3 statements, 0
// savepoint statements and 484 allocations. On 2026-11-20 One by key sent
// no key read (ADR 0092): 2 statements, 0 savepoint statements and 446
// allocations in each of three runs; the budget is 446 plus 10%, 491,
// rounded up to 500. On 2026-11-25 the server became the application's own
// composition of gqlgenx's pieces (Transactioner, RequestLimit, CostLimit,
// ResponseLimit, QuietValidation), whose field hooks wrap the operation's
// middleware instead of adding a closure per field, and whose validation
// runs as one rule: 2 statements, 0 savepoint statements and 444
// allocations in each of three runs, and 450, 451 and 452 under -race, as
// CI runs it. The budget is the highest measurement plus 1%, rounded up to
// 456: -race varies by a few allocations from run to run. On 2026-12-10
// QuietValidation's field rule became a rule of its own, so that gqlgen
// without SetDisableSuggestion still runs the other rules: 452 allocations
// in each of three runs, and 458 to 460 under -race in five. The budget is
// 460 plus 1%, rounded up to 465.
const (
	mutationStmts        = 2
	mutationAllocsBudget = 465
)

// TestMutationBudget pins what one mutation costs: the statements it sends,
// none of them a savepoint's, and its allocations.
func TestMutationBudget(t *testing.T) {
	probe, err := sql.Open("sqlite", "")
	if err != nil {
		t.Fatal(err)
	}
	drv := probe.Driver()
	_ = probe.Close()
	var savepoints, stmts atomic.Int64
	sqlDB := sql.OpenDB(savepointCounter{drv, sqliteDSN(filepath.Join(t.TempDir(), "graphql.db")), &savepoints})
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := open(t.Context(), sqlDB, velox.WithAround(func(ctx context.Context, st *velox.Statement, next func(context.Context) error) error {
		stmts.Add(1)
		return next(ctx)
	}))
	if err != nil {
		t.Fatal(err)
	}
	if err := seed(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	h := orgFromHeader(server(db))
	send := func() []byte {
		body, err := json.Marshal(map[string]any{"query": budgetMutation})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/graphql", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Org-ID", "1")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Body.Bytes()
	}

	const want = `{"data":{"updateLabel":{"rank":9}}}`
	stmts.Store(0)
	savepoints.Store(0)
	resp := send()
	sent, sps := stmts.Load(), savepoints.Load()
	if got := string(resp); got != want {
		t.Fatalf("response %s, want %s", got, want)
	}
	// Each measured send's response is checked after the runs, so that an
	// error path is not measured unnoticed.
	var bad []byte
	allocs := testing.AllocsPerRun(20, func() {
		if b := send(); bad == nil && string(b) != want {
			bad = b
		}
	})
	if bad != nil {
		t.Fatalf("a measured send's response %s, want %s", bad, want)
	}
	t.Logf("%d statements, %d savepoint statements, %.0f allocs", sent, sps, allocs)
	if sent != mutationStmts {
		t.Errorf("statements: %d, want %d", sent, mutationStmts)
	}
	if sps != 0 {
		t.Errorf("savepoint statements: %d, want 0: an UPDATE of columns alone needs no savepoint", sps)
	}
	if !pinnedGqlgenBuilt() {
		t.Skipf("the allocation budget is for gqlgen %s only", pinnedGqlgen)
	}
	if allocs > mutationAllocsBudget {
		t.Errorf("the mutation made %.0f allocations, over the budget of %d", allocs, mutationAllocsBudget)
	}
}

// savepointCounter opens connections of drv to the SQLite file at path that
// count the SAVEPOINT and RELEASE statements they send in n.
type savepointCounter struct {
	drv  driver.Driver
	path string
	n    *atomic.Int64
}

func (c savepointCounter) Connect(context.Context) (driver.Conn, error) {
	conn, err := c.drv.Open(c.path)
	if err != nil {
		return nil, err
	}
	return savepointCountConn{conn.(savepointCountInner), c.n}, nil
}

func (c savepointCounter) Driver() driver.Driver { return c.drv }

// savepointCountInner is what the wrapped SQLite connection implements, and
// savepointCountConn passes on.
type savepointCountInner interface {
	driver.Conn
	driver.ExecerContext
	driver.QueryerContext
	driver.ConnBeginTx
	driver.ConnPrepareContext
}

// savepointCountConn is a SQLite connection that counts its SAVEPOINT and
// RELEASE statements in n.
type savepointCountConn struct {
	savepointCountInner
	n *atomic.Int64
}

func (c savepointCountConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	if strings.HasPrefix(q, "SAVEPOINT") || strings.HasPrefix(q, "RELEASE") {
		c.n.Add(1)
	}
	return c.savepointCountInner.ExecContext(ctx, q, args)
}

// pinnedGqlgenBuilt reports whether this binary was built with the gqlgen the
// allocation budget is for.
func pinnedGqlgenBuilt() bool {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return false
	}
	for _, d := range info.Deps {
		if d.Path == "github.com/99designs/gqlgen" {
			if d.Replace != nil {
				d = d.Replace
			}
			return d.Version == pinnedGqlgen
		}
	}
	return false
}
