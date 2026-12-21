package gqlgraph_test

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/contrib/graphql/veloxgql"
	"github.com/syssam/velox/contrib/graphql/veloxgql/gqlgraph"
	"github.com/syssam/velox/untyped"
)

// The tests of entgql's paging, which velox's connections share: msgpack
// cursors, the tie order of one term, the page flags at a cursor, and plain
// foreign-key predicates (ADR 0156).

// user is a user of a running server's probe: a key, a name and a nullable
// age.
type user struct {
	ID   int64
	Name string
	Age  *int64
}

var users = struct {
	ID   velox.NumberCol[user, int64]
	Name velox.StringCol[user, string]
	Age  velox.NullNumberCol[user, int64]
}{ID: velox.NumberCol[user, int64]{I: 0}, Name: velox.StringCol[user, string]{I: 1}, Age: velox.NullNumberCol[user, int64]{I: 2}}

var userMeta velox.MetaOnce[user]

func (*user) VeloxMeta() *velox.Meta[user] { return userMeta.Load(userDescriptor) }

func userDescriptor() velox.Descriptor[user] {
	return velox.Descriptor[user]{
		Table:      "users",
		Columns:    []velox.ColumnDescriptor{{Field: "ID", Name: "id"}, {Field: "Name", Name: "name"}, {Field: "Age", Name: "age"}},
		PrimaryKey: []int{0},
		FieldPtr: func(x *user, i int) any {
			switch i {
			case 0:
				return &x.ID
			case 1:
				return &x.Name
			case 2:
				return &x.Age
			}
			return nil
		},
	}
}

func userName(dir veloxgql.OrderDirection) gqlgraph.OrderTerm[user] {
	return gqlgraph.TermOf[user]("NAME", dir, int(users.Name.I))
}

func userAge(dir veloxgql.OrderDirection) gqlgraph.OrderTerm[user] {
	return gqlgraph.TermOf[user]("AGE", dir, int(users.Age.I))
}

func userID(dir veloxgql.OrderDirection) gqlgraph.OrderTerm[user] {
	return gqlgraph.TermOf[user]("ID", dir, int(users.ID.I))
}

func userKey() []gqlgraph.OrderTerm[user] {
	return []gqlgraph.OrderTerm[user]{gqlgraph.TermOf[user]("id", veloxgql.OrderDirectionAsc, int(users.ID.I))}
}

// usersDB opens an in-memory SQLite database with the users of names and
// ages, of the keys 1, 2, …
func usersDB(t *testing.T, names []string, ages []any, opts ...velox.Option) *velox.DB {
	t.Helper()
	sqlDB, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	sqlDB.SetMaxOpenConns(1)
	if _, err := sqlDB.Exec(`CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL, age INTEGER)`); err != nil {
		t.Fatal(err)
	}
	for i, name := range names {
		if _, err := sqlDB.Exec(`INSERT INTO users (id, name, age) VALUES (?, ?, ?)`, i+1, name, ages[i]); err != nil {
			t.Fatal(err)
		}
	}
	return velox.Open(velox.SQLite, sqlDB, opts...)
}

// probeUsers opens the database of the probe's P cases: User-5 to User-1,
// with the ages 30, NULL, 20, NULL and 40.
func probeUsers(t *testing.T) *velox.DB {
	t.Helper()
	return usersDB(t, []string{"User-5", "User-4", "User-3", "User-2", "User-1"}, []any{30, nil, 20, nil, 40},
		veloxgql.WithEntgqlCursors())
}

// msgpackCursor is s, a msgpack cursor, as the client sends it back.
func msgpackCursor(t *testing.T, s string) *veloxgql.Cursor {
	t.Helper()
	var c veloxgql.Cursor
	if err := c.UnmarshalGQL(s); err != nil {
		t.Fatalf("UnmarshalGQL(%q): %v", s, err)
	}
	return &c
}

// TestMsgpackCursor: a msgpack cursor (the probe's) pages as entgql pages
// from it, reading its value as the current order's; one whose number of
// values is not the order's number of terms is refused as a cursor taken
// under another order.
func TestMsgpackCursor(t *testing.T) {
	ctx := context.Background()
	db := probeUsers(t)
	asc, desc := veloxgql.OrderDirectionAsc, veloxgql.OrderDirectionDesc
	for _, c := range []struct {
		name  string
		s     string // the cursor: after, or before when back
		back  bool
		order []gqlgraph.OrderTerm[user]
		want  []int64
		next  bool
		prev  bool
	}{
		// VP:P2: users(first: 2, after: "gqFpAqF2wA").
		{"P2 first 2 after id 2", "gqFpAqF2wA", false, nil, []int64{3, 4}, true, true},
		// VP:P4: users(last: 2, before: "gqFpBKF2wA").
		{"P4 last 2 before id 4", "gqFpBKF2wA", true, nil, []int64{2, 3}, true, true},
		// VP:P11b: users(first: 2, after: "gqFpAqF2plVzZXItNA", orderBy: {field: NAME, direction: DESC}).
		{"P11b name DESC after User-4", "gqFpAqF2plVzZXItNA", false, []gqlgraph.OrderTerm[user]{userName(desc)}, []int64{3, 4}, true, true},
		// The probe's AGE ASC cursor of id 3, age 20 (VP:P12): 1 and 5
		// follow; the NULLs, which velox puts last (ADR 0032), come after
		// them.
		{"age ASC after age 20", "gqFpA6F2FA", false, []gqlgraph.OrderTerm[user]{userAge(asc)}, []int64{1, 5}, true, true},
		// The probe's AGE ASC cursor of id 4, whose age is NULL (v nil): the
		// nil stays the term's NULL, not the key, as AGE is not the key's
		// column. AGE ASC with NULLs last is 3, 1, 5, 2, 4, so nothing
		// follows (NULL, 4); were the nil read as the key, age 4, rows 3 and
		// 1 would.
		{"age ASC after a NULL age", "gqFpBKF2wA", false, []gqlgraph.OrderTerm[user]{userAge(asc)}, []int64{}, false, true},
		// orderBy ID: such a cursor holds the key alone, Cursor{ID}, as for
		// the default order; the ID term's value is the key.
		{"ID ASC after id 2", "gqFpAqF2wA", false, []gqlgraph.OrderTerm[user]{userID(asc)}, []int64{3, 4}, true, true},
		{"ID DESC after id 4", "gqFpBKF2wA", false, []gqlgraph.OrderTerm[user]{userID(desc)}, []int64{3, 2}, true, true},
		{"ID DESC last 2 before id 2", "gqFpAqF2wA", true, []gqlgraph.OrderTerm[user]{userID(desc)}, []int64{4, 3}, true, true},
		// The probe's last cursor in the default order: nothing after it.
		{"first 2 after id 5", "gqFpBaF2wA", false, nil, []int64{}, false, true},
		// entgql's own cursor, {"i": 2} with v left out.
		{"entgql's first 2 after id 2", "gaFpAg", false, nil, []int64{3, 4}, true, true},
	} {
		args := func() gqlgraph.Args {
			if c.back {
				return gqlgraph.Args{Last: new(2), Before: msgpackCursor(t, c.s)}
			}
			return gqlgraph.Args{First: new(2), After: msgpackCursor(t, c.s)}
		}
		got, err := gqlgraph.PageWith(ctx, db.Query[user](), "User", args(), c.order, userKey())
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if ids := userIDs(got.Rows); !slices.Equal(ids, c.want) || got.Info.HasNextPage != c.next || got.Info.HasPreviousPage != c.prev {
			t.Errorf("%s: %v next %v prev %v, want %v next %v prev %v", c.name, ids, got.Info.HasNextPage, got.Info.HasPreviousPage, c.want, c.next, c.prev)
		}
		// The page's own cursors are velox's.
		for _, cur := range got.Cursors {
			if cur.Type != "User" {
				t.Errorf("%s: a cursor %+v, want velox's", c.name, cur)
			}
		}
	}

	// Refused: values of another number than the order's terms, and a
	// value of another type.
	for _, c := range []struct {
		name  string
		s     string
		order []gqlgraph.OrderTerm[user]
		why   string
	}{
		{"a name cursor under the key", "gqFpAqF2plVzZXItNA", nil, "taken under another order"},
		// orderBy ID: the cursor's one value is the ID term's, which must be
		// the key or nil; "User-4" is NAME's. It was dropped, and the
		// cursor read as id 2's.
		{"a name cursor under ID", "gqFpAqF2plVzZXItNA", []gqlgraph.OrderTerm[user]{userID(asc)}, "taken under another order"},
		{"a name cursor under name and age", "gqFpAqF2plVzZXItNA", []gqlgraph.OrderTerm[user]{userName(asc), userAge(asc)}, "taken under another order"},
		{"a key cursor under name and age", "gqFpAqF2wA", []gqlgraph.OrderTerm[user]{userName(asc), userAge(asc)}, "taken under another order"},
		{"two values under name", "gqFp0wAAAAAAAAAJoXaSoWLTAAAAAAAAAB4", []gqlgraph.OrderTerm[user]{userName(asc)}, "taken under another order"},
		// A nil value under a NOT NULL name: not a string.
		{"a key cursor under name", "gqFpAqF2wA", []gqlgraph.OrderTerm[user]{userName(asc)}, "not a string"},
		{"a name under age", "gqFpAqF2plVzZXItNA", []gqlgraph.OrderTerm[user]{userAge(asc)}, "not an int64"},
	} {
		_, err := gqlgraph.PageWith(ctx, db.Query[user](), "User", gqlgraph.Args{First: new(2), After: msgpackCursor(t, c.s)}, c.order, userKey())
		if !errors.Is(err, veloxgql.ErrBadCursor) || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: %v, want ErrBadCursor, %s", c.name, err, c.why)
		}
	}

	// Without WithEntgqlCursors a msgpack cursor is refused, as any text
	// that is not velox's cursor is, and nothing is read.
	plain := usersDB(t, []string{"User-1"}, []any{nil})
	if _, err := gqlgraph.PageWith(ctx, plain.Query[user](), "User", gqlgraph.Args{First: new(2), After: msgpackCursor(t, "gqFpAqF2wA")}, nil, userKey()); !errors.Is(err, veloxgql.ErrBadCursor) || !strings.Contains(err.Error(), "entgql") {
		t.Errorf("a msgpack cursor without WithEntgqlCursors: %v, want ErrBadCursor", err)
	}

	// A key of two columns: a msgpack cursor holds one, so none is read.
	twoKey := []gqlgraph.OrderTerm[user]{gqlgraph.TermOf[user]("name", asc, int(users.Name.I)), gqlgraph.TermOf[user]("id", asc, int(users.ID.I))}
	if _, err := gqlgraph.PageWith(ctx, db.Query[user](), "User", gqlgraph.Args{First: new(2), After: msgpackCursor(t, "gqFpAqF2wA")}, nil, twoKey); !errors.Is(err, veloxgql.ErrBadCursor) {
		t.Errorf("a key of two columns: %v, want ErrBadCursor", err)
	}
}

type hideOwnerKey struct{}

// hideOwner is a context under which hideOwnerFilter hides owner 1.
func hideOwner() context.Context {
	return context.WithValue(context.Background(), hideOwnerKey{}, true)
}

// hideOwnerFilter is a WithFilter filter that hides owner 1 from reads under
// hideOwner's context, and restricts nothing else.
func hideOwnerFilter(ctx context.Context, _ *velox.DB, fe velox.FilterEntity, op velox.Op) (velox.Predicate, error) {
	if fe.Name() != "owner" || op != velox.OpSelect || ctx.Value(hideOwnerKey{}) == nil {
		return velox.Allow(), nil
	}
	return velox.FieldNEQ("id", 1), nil
}

func userIDs(rows []*user) []int64 {
	out := make([]int64, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}

// TestTieOrder: an order of one term breaks ties by the key in the term's
// direction, as entgql does (VP-ties T1, T2: NAME DESC gives 5, 3, 1, 4,
// 2); an order of two terms keeps the key ASC, as entgql does too, unless
// it ends on the key, which then takes no key term after it. Paging
// forward and backward by the cursors walks the same order with no gap and
// no duplicate.
func TestTieOrder(t *testing.T) {
	ctx := context.Background()
	// VP-ties' users: B, A, B, A, B, all of one age.
	db := usersDB(t, []string{"B", "A", "B", "A", "B"}, []any{1, 1, 1, 1, 1})
	asc, desc := veloxgql.OrderDirectionAsc, veloxgql.OrderDirectionDesc
	for _, c := range []struct {
		name  string
		order []gqlgraph.OrderTerm[user]
		want  []int64
	}{
		{"T1 name ASC", []gqlgraph.OrderTerm[user]{userName(asc)}, []int64{2, 4, 1, 3, 5}},
		{"T1 name DESC", []gqlgraph.OrderTerm[user]{userName(desc)}, []int64{5, 3, 1, 4, 2}},
		{"name DESC, age DESC", []gqlgraph.OrderTerm[user]{userName(desc), userAge(desc)}, []int64{1, 3, 5, 2, 4}},
		// An order that ends on the key sets the ties' direction itself, as
		// in entgql: the newest of each name first.
		{"name ASC, ID DESC", []gqlgraph.OrderTerm[user]{userName(asc), userID(desc)}, []int64{4, 2, 5, 3, 1}},
		{"ID DESC", []gqlgraph.OrderTerm[user]{userID(desc)}, []int64{5, 4, 3, 2, 1}},
	} {
		want := c.want
		page := func(args gqlgraph.Args) *gqlgraph.PageOf[user] {
			t.Helper()
			p, err := gqlgraph.PageWith(ctx, db.Query[user](), "User", args, c.order, userKey())
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			return p
		}
		if got := userIDs(page(gqlgraph.Args{First: new(5)}).Rows); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", c.name, got, want)
		}
		// VP-ties T2: last 2 is the order's last two.
		if p := page(gqlgraph.Args{Last: new(2)}); !slices.Equal(userIDs(p.Rows), want[3:]) || p.Info.HasNextPage || !p.Info.HasPreviousPage {
			t.Errorf("%s: last 2 %v %+v, want %v, a previous page only", c.name, userIDs(p.Rows), p.Info, want[3:])
		}
		var walk []int64
		args := gqlgraph.Args{First: new(2)}
		for {
			p := page(args)
			walk = append(walk, userIDs(p.Rows)...)
			if !p.Info.HasNextPage {
				break
			}
			args.After = wire(t, *p.Info.EndCursor)
		}
		if !slices.Equal(walk, want) {
			t.Errorf("%s: forward walk %v, want %v", c.name, walk, want)
		}
		walk = nil
		args = gqlgraph.Args{Last: new(2)}
		for {
			p := page(args)
			walk = append(userIDs(p.Rows), walk...)
			if !p.Info.HasPreviousPage {
				break
			}
			args.Before = wire(t, *p.Info.StartCursor)
		}
		if !slices.Equal(walk, want) {
			t.Errorf("%s: backward walk %v, want %v", c.name, walk, want)
		}
	}
}

// TestOrderEndingOnKey: an order that ends on the key takes no key term
// after it, as entgql: a cursor holds the name and the key, nothing more.
// entgql's msgpack cursor of such an order, which holds a value for the
// key term too, pages from where it was taken.
func TestOrderEndingOnKey(t *testing.T) {
	ctx := context.Background()
	db := usersDB(t, []string{"B", "A", "B", "A", "B"}, []any{1, 1, 1, 1, 1}, veloxgql.WithEntgqlCursors())
	asc, desc := veloxgql.OrderDirectionAsc, veloxgql.OrderDirectionDesc
	order := []gqlgraph.OrderTerm[user]{userName(asc), userID(desc)}
	p, err := gqlgraph.PageWith(ctx, db.Query[user](), "User", gqlgraph.Args{First: new(2)}, order, userKey())
	if err != nil {
		t.Fatal(err)
	}
	if cur := p.Cursors[0]; len(cur.Terms) != 1 || cur.Terms[0].Field != "NAME" || cur.Key != int64(4) {
		t.Errorf("cursor %+v, want the term NAME and the key 4", cur)
	}
	// entgql's {"i": 2, "vs": ["A", 2]}: after A's id 2 come B's 5 and 3.
	p, err = gqlgraph.PageWith(ctx, db.Query[user](), "User", gqlgraph.Args{First: new(2), After: msgpackCursor(t, "gqFpAqJ2c5KhQQI")}, order, userKey())
	if err != nil {
		t.Fatal(err)
	}
	if got := userIDs(p.Rows); !slices.Equal(got, []int64{5, 3}) {
		t.Errorf("after entgql's cursor: %v, want [5 3]", got)
	}
}

// TestDefaultOrder: a type's DefaultOrder orders by the key when orderBy is
// empty, and breaks the ties of any orderBy that does not end on the key:
// DESC lists the newest first, and the newest first within each name.
// Paging backward walks the same order.
func TestDefaultOrder(t *testing.T) {
	ctx := context.Background()
	db := usersDB(t, []string{"B", "A", "B", "A", "B"}, []any{1, 1, 1, 1, 1})
	asc, desc := veloxgql.OrderDirectionAsc, veloxgql.OrderDirectionDesc
	for _, c := range []struct {
		name  string
		order []gqlgraph.OrderTerm[user]
		want  []int64
	}{
		{"no orderBy", nil, []int64{5, 4, 3, 2, 1}},
		{"name ASC", []gqlgraph.OrderTerm[user]{userName(asc)}, []int64{4, 2, 5, 3, 1}},
		{"name DESC", []gqlgraph.OrderTerm[user]{userName(desc)}, []int64{5, 3, 1, 4, 2}},
		{"name ASC, age ASC", []gqlgraph.OrderTerm[user]{userName(asc), userAge(asc)}, []int64{4, 2, 5, 3, 1}},
		// An orderBy that ends on the key keeps its own direction.
		{"name ASC, ID ASC", []gqlgraph.OrderTerm[user]{userName(asc), userID(asc)}, []int64{2, 4, 1, 3, 5}},
	} {
		page := func(args gqlgraph.Args) *gqlgraph.PageOf[user] {
			t.Helper()
			p, err := gqlgraph.PageDefault(ctx, db.Query[user](), "User", args, c.order, userKey(), desc)
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			return p
		}
		if got := userIDs(page(gqlgraph.Args{First: new(5)}).Rows); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
		var walk []int64
		args := gqlgraph.Args{Last: new(2)}
		for {
			p := page(args)
			walk = append(userIDs(p.Rows), walk...)
			if !p.Info.HasPreviousPage {
				break
			}
			args.Before = wire(t, *p.Info.StartCursor)
		}
		if !slices.Equal(walk, c.want) {
			t.Errorf("%s: backward walk %v, want %v", c.name, walk, c.want)
		}
	}
}

// TestPageFlags: a forward page after a cursor has a previous page, and a
// backward page before one a next page, as entgql says (VP:P2, VP:P4), even
// when the cursor is the first or the last row; without a cursor the flag
// is false.
func TestPageFlags(t *testing.T) {
	ctx := context.Background()
	db, _ := peopleDB(t)
	all, err := gqlgraph.PageWith(ctx, db.Query[person](), "Person", gqlgraph.Args{First: new(10)}, nil, personKey())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name       string
		args       gqlgraph.Args
		next, prev bool
	}{
		{"first 3", gqlgraph.Args{First: new(3)}, true, false},
		{"first 3 after row 1", gqlgraph.Args{First: new(3), After: wire(t, all.Cursors[0])}, true, true},
		{"first 3 after row 10", gqlgraph.Args{First: new(3), After: wire(t, all.Cursors[9])}, false, true},
		{"last 3", gqlgraph.Args{Last: new(3)}, false, true},
		{"last 3 before row 10", gqlgraph.Args{Last: new(3), Before: wire(t, all.Cursors[9])}, true, true},
		{"last 3 before row 1", gqlgraph.Args{Last: new(3), Before: wire(t, all.Cursors[0])}, true, false},
		{"no size, before row 2", gqlgraph.Args{Before: wire(t, all.Cursors[1])}, true, false},
	} {
		p, err := gqlgraph.PageWith(ctx, db.Query[person](), "Person", c.args, nil, personKey())
		if err != nil {
			t.Fatal(err)
		}
		if p.Info.HasNextPage != c.next || p.Info.HasPreviousPage != c.prev {
			t.Errorf("%s: next %v prev %v, want %v %v", c.name, p.Info.HasNextPage, p.Info.HasPreviousPage, c.next, c.prev)
		}
	}
}

// TestForeignKeyPlain: a foreign key's predicates are the column's alone,
// as SQL and entgql have them: a WithFilter filter hiding a child's owner
// changes no result and adds no EXISTS. Under LenientFilters a false IsNil
// or NotNil adds nothing; without it a false IsNil is NotNil.
func TestForeignKeyPlain(t *testing.T) {
	_, raw, _ := edgeDB(t)
	l := &edgeLog{sql: map[string][]string{}}
	db := velox.Open(velox.SQLite, raw, velox.WithFilter(hideOwnerFilter), velox.WithAround(l.around))
	tru, fls := new(true), new(false)
	one, two := int64(1), int64(2)
	ownerCol := int(children.OwnerID.I)
	all := []int64{1, 2, 3, 4, 5, 6, 7}
	for _, c := range []struct {
		name    string
		lenient bool
		o       gqlgraph.Ops[int64]
		want    []int64
	}{
		{"ownerIDIsNil true", false, gqlgraph.Ops[int64]{IsNil: tru}, []int64{7}},
		{"ownerIDIsNil false, lenient", true, gqlgraph.Ops[int64]{IsNil: fls}, all},
		{"ownerIDIsNil false", false, gqlgraph.Ops[int64]{IsNil: fls}, []int64{1, 2, 3, 4, 5, 6}},
		{"ownerIDNotNil true", false, gqlgraph.Ops[int64]{NotNil: tru}, []int64{1, 2, 3, 4, 5, 6}},
		{"ownerIDNotNil false, lenient", true, gqlgraph.Ops[int64]{NotNil: fls}, all},
		{"ownerIDNotNil false", false, gqlgraph.Ops[int64]{NotNil: fls}, []int64{7}},
		{"ownerID 1", false, gqlgraph.Ops[int64]{EQ: &one}, []int64{1, 2, 3, 4}},
		{"ownerID 2", false, gqlgraph.Ops[int64]{EQ: &two}, []int64{5, 6}},
		{"ownerIDNEQ 2", false, gqlgraph.Ops[int64]{NEQ: &two}, []int64{1, 2, 3, 4}},
		{"ownerIDIn 1, 2", false, gqlgraph.Ops[int64]{In: []int64{1, 2}}, []int64{1, 2, 3, 4, 5, 6}},
		{"ownerIDNotIn 2", false, gqlgraph.Ops[int64]{NotIn: []int64{2}}, []int64{1, 2, 3, 4}},
		{"ownerIDGT 1", false, gqlgraph.Ops[int64]{GT: &one}, []int64{5, 6}},
	} {
		typ := gqlgraph.TableType[child]("Child")
		typ.LenientFilters = c.lenient
		f := gqlgraph.NewFilter(context.Background(), typ)
		gqlgraph.EdgeIDField(f, "ownerID", ownerCol, c.o)
		p, err := f.Pred()
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		tbl := untyped.TableOf[child]()
		for _, ctx := range []context.Context{context.Background(), hideOwner()} {
			l.take("children")
			rows, err := untyped.Query(db, tbl).Where(p).OrderBy(velox.OrderTerm{Column: 0}).AllowUnbounded().All(ctx)
			if err != nil {
				t.Fatal(err)
			}
			got := []int64{}
			for i := range rows.Len() {
				got = append(got, *tbl.Field(rows.At(i), 0).(*int64))
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("%s: %v, want %v", c.name, got, c.want)
			}
			if ran := l.take("children"); len(ran) != 1 || strings.Contains(ran[0], "EXISTS") {
				t.Errorf("%s: %q, want one statement with no EXISTS", c.name, ran)
			}
		}
	}
}

// TestForeignKeyGenerated: through gqlgraph.Predicate, the path velox-gen's
// generated where inputs take, a foreign key's predicates are the column's
// alone, with no EXISTS, when a WithFilter filter hides the owner.
func TestForeignKeyGenerated(t *testing.T) {
	_, raw, _ := edgeDB(t)
	l := &edgeLog{sql: map[string][]string{}}
	db := velox.Open(velox.SQLite, raw, velox.WithFilter(hideOwnerFilter), velox.WithAround(l.around))
	tru := new(true)
	one := int64(1)
	typ := gqlgraph.TableType[child]("Child")
	typ.WhereFields = childInType.WhereFields
	tbl := untyped.TableOf[child]()
	for _, c := range []struct {
		name string
		w    *childIn
		want []int64
	}{
		{"ownerID 1", &childIn{OwnerID: &one}, []int64{1, 2, 3, 4}},
		{"ownerIDIn 1", &childIn{OwnerIDIn: []int64{1}}, []int64{1, 2, 3, 4}},
		{"ownerIDIsNil", &childIn{OwnerIDIsNil: tru}, []int64{7}},
		{"ownerIDNotNil", &childIn{OwnerIDNotNil: tru}, []int64{1, 2, 3, 4, 5, 6}},
	} {
		p, err := gqlgraph.Predicate(context.Background(), typ, c.w)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		l.take("children")
		rows, err := untyped.Query(db, tbl).Where(p).OrderBy(velox.OrderTerm{Column: 0}).AllowUnbounded().All(hideOwner())
		if err != nil {
			t.Fatal(err)
		}
		got := []int64{}
		for i := range rows.Len() {
			got = append(got, *tbl.Field(rows.At(i), 0).(*int64))
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
		if ran := l.take("children"); len(ran) != 1 || strings.Contains(ran[0], "EXISTS") {
			t.Errorf("%s: %q, want one statement with no EXISTS", c.name, ran)
		}
	}
}

// TestMsgpackWindow: msgpack cursors bound a window as velox's own do, the
// one it ends at making that side's flag true. A window whose cursors are
// the same row, or in the wrong order, holds no rows and is no error.
func TestMsgpackWindow(t *testing.T) {
	ctx := context.Background()
	db := probeUsers(t)
	id2, id4 := "gqFpAqF2wA", "gqFpBKF2wA" // the probe's cursors of users 2 and 4
	for _, c := range []struct {
		name          string
		after, before string
		first, last   *int
		want          []int64
	}{
		{"between 2 and 4", id2, id4, nil, nil, []int64{3}},
		{"first 1 between 2 and 4", id2, id4, new(1), nil, []int64{3}},
		{"last 1 between 2 and 4", id2, id4, nil, new(1), []int64{3}},
		{"the same row", id2, id2, nil, nil, []int64{}},
		{"4 to 2", id4, id2, nil, nil, []int64{}},
		{"first 2 before 4", "", id4, new(2), nil, []int64{1, 2}},
		{"last 2 after 2", id2, "", nil, new(2), []int64{4, 5}},
	} {
		var args gqlgraph.Args
		args.First, args.Last = c.first, c.last
		if c.after != "" {
			args.After = msgpackCursor(t, c.after)
		}
		if c.before != "" {
			args.Before = msgpackCursor(t, c.before)
		}
		got, err := gqlgraph.PageWith(ctx, db.Query[user](), "User", args, nil, userKey())
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if ids := userIDs(got.Rows); !slices.Equal(ids, c.want) {
			t.Errorf("%s: %v, want %v", c.name, ids, c.want)
		}
		if c.after != "" && c.before != "" && (!got.Info.HasNextPage || !got.Info.HasPreviousPage) {
			t.Errorf("%s: next %v prev %v, want both: a window's cursors are rows beyond it", c.name, got.Info.HasNextPage, got.Info.HasPreviousPage)
		}
	}
}
