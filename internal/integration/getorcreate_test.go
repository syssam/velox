package integration

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/apitest/fixture"
	"github.com/syssam/velox/internal/testmodel"
	"github.com/syssam/velox/scope"
	"github.com/syssam/velox/untyped"
)

// gocHook, when set, runs as an insert hook of Invoice on the DBs of
// withGocHook.
var gocHook func(ctx context.Context, m *velox.Mutation) error

// withGocHook opens the targets with Invoice's insert hook gocHook.
var withGocHook = velox.WithHooks[testmodel.Invoice](velox.Before(func(ctx context.Context, m *velox.Mutation) error {
	if gocHook != nil {
		return gocHook(ctx, m)
	}
	return nil
}, velox.OpInsert))

// countInvoices counts the invoices of org whose number is number, read
// without velox.
func countInvoices(t *testing.T, tg target, org int64, number string) int {
	t.Helper()
	var n int
	if err := tg.direct.QueryRowContext(ctx, rebind(tg.d, "SELECT COUNT(*) FROM invoices WHERE org_id = ? AND number = ?"), org, number).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// insertInvoiceDirect inserts an invoice of org numbered number without
// velox, as another program would.
func insertInvoiceDirect(ctx context.Context, tg target, org int64, number string) error {
	_, err := tg.direct.ExecContext(ctx, rebind(tg.d, "INSERT INTO invoices (created_at, updated_at, org_id, number, total, paid, note, data) VALUES (?, ?, ?, ?, ?, ?, ?, ?)"),
		t0, t0, org, number, 7, false, "theirs", []byte("d"))
	return err
}

// TestGetOrCreate: GetOrCreate inserts the row when none holds its key, and
// reads the row that does into the entity without inserting, by the values
// Set stores; the found row runs no insert hook.
func TestGetOrCreate(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		hooks := 0
		gocHook = func(context.Context, *velox.Mutation) error { hooks++; return nil }
		t.Cleanup(func() { gocHook = nil })

		x := newInvoice(3, "NEW")
		created, err := tg.db.Insert(&x).OnConflict(I.OrgID, I.Number).GetOrCreate(ctx)
		if err != nil || !created || x.ID == 0 || hooks != 1 {
			t.Fatalf("insert: created %v, ID %d, hooks %d, %v; want true, an ID, 1", created, x.ID, hooks, err)
		}
		y := newInvoice(3, "NEW")
		y.Total = 99
		created, err = tg.db.Insert(&y).OnConflict(I.Number, I.OrgID).GetOrCreate(ctx)
		if err != nil || created || y.ID != x.ID || y.Total != 1 || hooks != 1 {
			t.Errorf("found: created %v, ID %d, total %v, hooks %d, %v; want false, %d, 1, 1", created, y.ID, y.Total, hooks, err, x.ID)
		}
		if n := countInvoices(t, tg, 3, "NEW"); n != 1 {
			t.Errorf("rows numbered NEW: %d, want 1", n)
		}

		z := testmodel.Invoice{OrgID: 1, Data: []byte("d")}
		created, err = tg.db.Insert(&z).Set(I.Number.Set("INV-2")).OnConflict(I.OrgID, I.Number).GetOrCreate(ctx)
		if err != nil || created || z.ID != 2 || z.Note != "a note" || z.Total != 20 || hooks != 1 {
			t.Errorf("found by Set: created %v, %+v, hooks %d, %v; want invoice 2", created, z, hooks, err)
		}

		k := testmodel.Invoice{ID: 4, OrgID: 9, Number: "other", Data: []byte("d")}
		created, err = tg.db.Insert(&k).OnConflict(I.ID).GetOrCreate(ctx)
		if err != nil || created || k.Number != "500X" || k.OrgID != 1 {
			t.Errorf("found by key: created %v, %+v, %v; want invoice 4", created, k, err)
		}
	}, withGocHook)
}

// TestGetOrCreateAfterConcurrentInsert: a row another connection inserts
// between the read and the insert is kept, and read: outside a
// transaction, and inside one on PostgreSQL and MySQL, where the insert
// ends nothing and MySQL's read sees the row its snapshot predates. A row
// the transaction's own hook inserts is read the same way on every
// database.
func TestGetOrCreateAfterConcurrentInsert(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		t.Cleanup(func() { gocHook = nil })
		theirs := func(number string) func(context.Context, *velox.Mutation) error {
			return func(ctx context.Context, _ *velox.Mutation) error {
				gocHook = nil
				return insertInvoiceDirect(ctx, tg, 3, number)
			}
		}
		check := func(t *testing.T, x testmodel.Invoice, created bool, err error) {
			t.Helper()
			if err != nil || created || x.ID == 0 || x.Note != "theirs" || x.Total != 7 {
				t.Errorf("created %v, %+v, %v; want false and their row", created, x, err)
			}
		}

		gocHook = theirs("RACE")
		x := newInvoice(3, "RACE")
		created, err := tg.db.Insert(&x).OnConflict(I.OrgID, I.Number).GetOrCreate(ctx)
		check(t, x, created, err)

		if tg.d != velox.SQLite { // one connection: the transaction holds it
			gocHook = theirs("TX")
			var y testmodel.Invoice
			err = tg.db.Tx(ctx, func(ctx context.Context, tx *velox.DB) error {
				y = newInvoice(3, "TX")
				if n, err := tx.Query[testmodel.Invoice]().Where(I.OrgID.EQ(3), I.Number.EQ("TX")).Count(ctx); err != nil || n != 0 {
					t.Errorf("count before: %d, %v; want 0", n, err)
				}
				if created, err = tx.Insert(&y).OnConflict(I.OrgID, I.Number).GetOrCreate(ctx); err != nil {
					return err
				}
				// The transaction goes on.
				return tx.Insert(new(newInvoice(3, "AFTER"))).Exec(ctx)
			})
			check(t, y, created, err)
			if n := countInvoices(t, tg, 3, "AFTER"); n != 1 {
				t.Errorf("rows after GetOrCreate in the transaction: %d, want 1", n)
			}
		}

		gocHook = func(ctx context.Context, m *velox.Mutation) error {
			gocHook = nil
			own := newInvoice(3, "OWN")
			own.Note, own.Total = "theirs", 7
			return m.DB().Insert(&own).Exec(ctx)
		}
		var z testmodel.Invoice
		err = tg.db.Tx(ctx, func(ctx context.Context, tx *velox.DB) error {
			z = newInvoice(3, "OWN")
			if created, err = tx.Insert(&z).OnConflict(I.OrgID, I.Number).GetOrCreate(ctx); err != nil {
				return err
			}
			return tx.Insert(new(newInvoice(3, "AFTER2"))).Exec(ctx)
		})
		check(t, z, created, err)
		if n := countInvoices(t, tg, 3, "AFTER2"); n != 1 {
			t.Errorf("rows after GetOrCreate in the transaction: %d, want 1", n)
		}
	}, withGocHook)
}

// TestGetOrCreateRace: of goroutines that GetOrCreate one key at once, one
// inserts it, and every one gets its row; outside a transaction, and each
// in its own on PostgreSQL and MySQL (SQLite's one connection serves one
// transaction at a time).
func TestGetOrCreateRace(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		for _, inTx := range []bool{false, true} {
			if inTx && tg.d == velox.SQLite {
				continue
			}
			number := map[bool]string{false: "RACE", true: "RACETX"}[inTx]
			const n = 8
			var wg sync.WaitGroup
			ids := make([]int64, n)
			created := make([]bool, n)
			errs := make([]error, n)
			for i := range n {
				wg.Go(func() {
					run := func(ctx context.Context, db *velox.DB) error {
						x := newInvoice(3, number)
						c, err := db.Insert(&x).OnConflict(I.OrgID, I.Number).GetOrCreate(ctx)
						ids[i], created[i] = x.ID, c
						return err
					}
					if inTx {
						errs[i] = tg.db.Tx(ctx, run)
					} else {
						errs[i] = run(ctx, tg.db)
					}
				})
			}
			wg.Wait()
			made := 0
			for i := range n {
				if errs[i] != nil {
					t.Fatalf("tx %v: goroutine %d: %v", inTx, i, errs[i])
				}
				if created[i] {
					made++
				}
				if ids[i] == 0 || ids[i] != ids[0] {
					t.Errorf("tx %v: IDs %v, want one ID", inTx, ids)
					break
				}
			}
			if made != 1 {
				t.Errorf("tx %v: %d created, want 1", inTx, made)
			}
			if c := countInvoices(t, tg, 3, number); c != 1 {
				t.Errorf("tx %v: %d rows, want 1", inTx, c)
			}
		}
	})
}

// TestGetOrCreateScoped: a scoped entity's GetOrCreate finds the row of the
// caller's scope, whose column a hook fills, and inserts one in another
// scope; a row named in another scope is refused.
func TestGetOrCreateScoped(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		in1 := asIn1("ann")
		a := testmodel.Ticket{Owner: "ann", Title: "A1", InvoiceID: 1}
		created, err := tg.pdb.Insert(&a).OnConflict(Tk.OrgID, Tk.Title).GetOrCreate(in1)
		if err != nil || created || a.ID != 1 || a.OrgID != 1 || a.CreatedBy != "seed" {
			t.Errorf("hook-filled scope: created %v, %+v, %v; want ticket 1", created, a, err)
		}
		b := testmodel.Ticket{OrgID: 1, Owner: "ann", Title: "A1", InvoiceID: 1}
		created, err = tg.pdb.Insert(&b).OnConflict(Tk.OrgID, Tk.Title).GetOrCreate(in1)
		if err != nil || created || b.ID != 1 {
			t.Errorf("named scope: created %v, %+v, %v; want ticket 1", created, b, err)
		}

		in2 := testmodel.WithUser(testmodel.Org.With(context.Background(), int64(2)), "ann")
		c := testmodel.Ticket{Owner: "ann", Title: "A3", InvoiceID: 5}
		created, err = tg.pdb.Insert(&c).OnConflict(Tk.OrgID, Tk.Title).GetOrCreate(in2)
		if err != nil || !created || c.OrgID != 2 || c.ID == 5 {
			t.Errorf("other scope: created %v, %+v, %v; want a new ticket of org 2", created, c, err)
		}

		d := testmodel.Ticket{OrgID: 2, Owner: "ann", Title: "A1", InvoiceID: 5}
		created, err = tg.pdb.Insert(&d).OnConflict(Tk.OrgID, Tk.Title).GetOrCreate(in1)
		if !errors.Is(err, scope.ErrMismatch) || created || d.ID != 0 {
			t.Errorf("a row of org 2 from org 1: created %v, ID %d, %v; want %v", created, d.ID, err, scope.ErrMismatch)
		}
	})
}

// TestGetOrCreateHidden: a row the Read policy hides holds the key, so the
// insert conflicts and the second read sees nothing: a *PolicyError, and
// nothing inserted.
func TestGetOrCreateHidden(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		x := testmodel.Ticket{Owner: "ann", Title: "B1", InvoiceID: 1}
		created, err := tg.pdb.Insert(&x).OnConflict(Tk.OrgID, Tk.Title).GetOrCreate(asIn1("ann"))
		var pe *velox.PolicyError
		if !errors.As(err, &pe) || pe.Entity != "testmodel.Ticket" || pe.Op != velox.OpInsert || created ||
			!strings.Contains(err.Error(), "the existing row is hidden from this GetOrCreate") {
			t.Fatalf("GetOrCreate() of a hidden row = %v, %v, want false and the *PolicyError of a hidden row", created, err)
		}
		var n int
		if err := tg.direct.QueryRowContext(ctx, "SELECT COUNT(*) FROM tickets").Scan(&n); err != nil || n != len(seedTickets) {
			t.Errorf("tickets: %d, %v; want %d", n, err, len(seedTickets))
		}
	})
}

// TestGetOrCreateOtherKey: a conflict on another unique key than
// OnConflict's is the insert's error.
func TestGetOrCreateOtherKey(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		x := testmodel.Invoice{ID: 1, OrgID: 3, Number: "FRESH", Data: []byte("d")}
		created, err := tg.db.Insert(&x).OnConflict(I.OrgID, I.Number).GetOrCreate(ctx)
		if !velox.IsConstraintError(err) || created {
			t.Errorf("created %v, %v; want a constraint error", created, err)
		}
	})
}

// TestGetOrCreateSoftDeleted: a soft-deleted row holding a unique key that
// is not partial is hidden, so GetOrCreate fails with a *PolicyError; with
// the partial key of live rows, named by OnConflictWhere, it inserts.
func TestGetOrCreateSoftDeleted(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		softTables(t, tg)
		D := fixture.SDocs
		in1 := testmodel.Org.With(context.Background(), int64(1))
		if n, err := tg.pdb.Delete[fixture.SDoc]().Where(D.ID.EQ(2)).Exec(in1); err != nil || n != 1 {
			t.Fatalf("Delete: %d, %v", n, err)
		}
		if tg.d != velox.MySQL {
			x := fixture.SDoc{ID: 8, OwnerID: 1, Title: "b"}
			created, err := tg.pdb.Insert(&x).OnConflict(D.OrgID, D.Title).OnConflictWhere(D.DeletedAt.IsNull()).GetOrCreate(in1)
			if err != nil || !created || x.OrgID != 1 {
				t.Errorf("partial key: created %v, %+v, %v; want a new row", created, x, err)
			}
			tg.exec(t, "DELETE FROM s_docs WHERE id = 8")
			tg.exec(t, "DROP INDEX s_docs_org_title")
		}
		tg.exec(t, "CREATE UNIQUE INDEX s_docs_org_title_all ON s_docs (org_id, title)")
		y := fixture.SDoc{ID: 9, OwnerID: 1, Title: "b"}
		created, err := tg.pdb.Insert(&y).OnConflict(D.OrgID, D.Title).GetOrCreate(in1)
		var pe *velox.PolicyError
		if !errors.As(err, &pe) || created {
			t.Errorf("full key: created %v, %v; want a *PolicyError", created, err)
		}
	})
}

// TestGetOrCreateRefusals: GetOrCreate fails before anything is sent
// without OnConflict, with columns that are no unique key, with an
// upsert's update branch or another conflict target, on an InsertAll or
// an InsertBulk, with an edge setter, and with OnConflictWhere on MySQL.
func TestGetOrCreateRefusals(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		ins := func() velox.InsertQuery[testmodel.Invoice] {
			return tg.db.Insert(new(newInvoice(3, "REFUSED")))
		}
		on := func() velox.InsertQuery[testmodel.Invoice] { return ins().OnConflict(I.OrgID, I.Number) }
		cases := []struct {
			name string
			q    velox.InsertQuery[testmodel.Invoice]
			want string
		}{
			{"no OnConflict", ins(), "needs OnConflict"},
			{"not unique", ins().OnConflict(I.Number), "not the primary key or a unique index"},
			{"part of a key", ins().OnConflict(I.OrgID, I.Number, I.Total), "not the primary key or a unique index"},
			{"Update", on().Update(I.Total), "keeps the existing row"},
			{"UpdateAll", on().UpdateAll(), "keeps the existing row"},
			{"UpdateSet", on().UpdateSet(I.Total.Add(1)), "keeps the existing row"},
			{"UpdateWhere", on().Update(I.Total).UpdateWhere(I.Paid.EQ(true)), "keeps the existing row"},
			{"DoNothing", on().DoNothing(), "keeps the existing row"},
			{"OnConstraint", on().OnConstraint("invoices_org_number_uq"), "OnConstraint does not go with it"},
			{"InsertAll", tg.db.InsertAll([]testmodel.Invoice{newInvoice(3, "REFUSED")}).OnConflict(I.OrgID, I.Number), "not InsertAll"},
			{"InsertBulk", tg.db.InsertBulk(ins()).OnConflict(I.OrgID, I.Number), "InsertBulk has several"},
			{"edge setter", on().Set(I.Items.Add(1)), "no edge setter"},
		}
		if tg.d == velox.MySQL {
			cases = append(cases, struct {
				name string
				q    velox.InsertQuery[testmodel.Invoice]
				want string
			}{"OnConflictWhere", on().OnConflictWhere(I.Paid.EQ(false)), "MySQL does not have"})
		}
		for _, c := range cases {
			created, err := c.q.GetOrCreate(ctx)
			if err == nil || !strings.Contains(err.Error(), c.want) || created {
				t.Errorf("%s: created %v, %v; want an error with %q", c.name, created, err, c.want)
			}
		}
		if n := countInvoices(t, tg, 3, "REFUSED"); n != 0 {
			t.Errorf("rows numbered REFUSED: %d, want 0", n)
		}
	})
}

// TestGetOrCreateUntyped: untyped.TableInsert's GetOrCreate inserts, then
// finds, as InsertQuery's does, and refuses an insert without OnConflict.
func TestGetOrCreateUntyped(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		tbl := untyped.TableOf[testmodel.Invoice]()
		org, _ := tbl.Info().Column("org_id")
		number, _ := tbl.Info().Column("number")
		x := newInvoice(3, "UNTYPED")
		created, err := untyped.Insert(tg.db, tbl, &x).OnConflict(org, number).GetOrCreate(ctx)
		if err != nil || !created || x.ID == 0 {
			t.Fatalf("insert: created %v, ID %d, %v", created, x.ID, err)
		}
		y := newInvoice(3, "UNTYPED")
		created, err = untyped.Insert(tg.db, tbl, &y).OnConflict(org, number).GetOrCreate(ctx)
		if err != nil || created || y.ID != x.ID {
			t.Errorf("found: created %v, ID %d, %v; want false, %d", created, y.ID, err, x.ID)
		}
		if _, err := untyped.Insert(tg.db, tbl, &y).GetOrCreate(ctx); err == nil || !strings.Contains(err.Error(), "needs OnConflict") {
			t.Errorf("no OnConflict: %v", err)
		}
		// A column the table does not have fails the insert's own check.
		if created, err := untyped.Insert(tg.db, tbl, &y).OnConflict(99).GetOrCreate(ctx); err == nil || created {
			t.Errorf("GetOrCreate() with OnConflict(99) = %v, %v, want false and an error", created, err)
		}
	})
}

// gocTag is an entity whose unique key, Code, is nullable.
type gocTag struct {
	ID   int64
	Code *string
	Name string
}

var gocTagMeta velox.MetaOnce[gocTag]

func (*gocTag) VeloxMeta() *velox.Meta[gocTag] {
	return gocTagMeta.Load(func() velox.Descriptor[gocTag] {
		return velox.Descriptor[gocTag]{
			Table:      "goc_tags",
			Columns:    []velox.ColumnDescriptor{{Field: "ID", Name: "id"}, {Field: "Code", Name: "code"}, {Field: "Name", Name: "name"}},
			PrimaryKey: []int{0},
			Indexes:    []velox.IndexInfo{{Columns: []int{1}, Unique: true}},
			FieldPtr: func(x *gocTag, i int) any {
				return [...]any{&x.ID, &x.Code, &x.Name}[i]
			},
		}
	})
}

var gocTagCode = velox.NullStringCol[gocTag, string]{I: 1}

// gocTagHook, when set, is gocTag's insert hook on the DBs of withGocTagHook.
var gocTagHook velox.Hook

var withGocTagHook = velox.WithHooks[gocTag](func(next velox.Mutator) velox.Mutator {
	return velox.MutateFunc(func(ctx context.Context, m *velox.Mutation) error {
		if gocTagHook != nil {
			return gocTagHook(next).Mutate(ctx, m)
		}
		return next.Mutate(ctx, m)
	})
})

// gocTags creates goc_tags on tg.
func gocTags(t *testing.T, tg target) {
	t.Helper()
	ddl := map[velox.Dialect]string{
		velox.Postgres: "CREATE TABLE goc_tags (id bigint GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY, code text UNIQUE, name text NOT NULL)",
		velox.MySQL:    "CREATE TABLE goc_tags (id BIGINT AUTO_INCREMENT PRIMARY KEY, code VARCHAR(64) UNIQUE, name VARCHAR(64) NOT NULL)",
		velox.SQLite:   "CREATE TABLE goc_tags (id INTEGER PRIMARY KEY, code TEXT UNIQUE, name TEXT NOT NULL)",
	}[tg.d]
	tg.exec(t, "DROP TABLE IF EXISTS goc_tags")
	tg.exec(t, ddl)
	t.Cleanup(func() { gocTagHook = nil })
}

// TestGetOrCreateNullAndSkippedInsert: a NULL in OnConflict's column fails
// before anything is sent, as it matches no row; a hook that does not call
// next fails GetOrCreate, which then has no row to give.
func TestGetOrCreateNullAndSkippedInsert(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		gocTags(t, tg)
		created, err := tg.db.Insert(&gocTag{Name: "no code"}).OnConflict(gocTagCode).GetOrCreate(ctx)
		if err == nil || !strings.Contains(err.Error(), "holds NULL") || created {
			t.Errorf("NULL key: created %v, %v; want the NULL error", created, err)
		}
		gocTagHook = func(velox.Mutator) velox.Mutator {
			return velox.MutateFunc(func(context.Context, *velox.Mutation) error { return nil })
		}
		created, err = tg.db.Insert(&gocTag{Code: new("a"), Name: "a"}).OnConflict(gocTagCode).GetOrCreate(ctx)
		if err == nil || !strings.Contains(err.Error(), "a hook did not run the insert") || created {
			t.Errorf("skipped insert: created %v, %v; want the hook error", created, err)
		}
	}, withGocTagHook)
}

// TestGetOrCreateRecords: a recording DB reports the row GetOrCreate
// inserts, and none for a row it finds, before or after its insert.
func TestGetOrCreateRecords(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		gocTags(t, tg)
		var changes []velox.Change
		rdb := tg.db.Record(velox.RecordFunc(func(_ context.Context, _ *velox.DB, cs []velox.Change) error {
			changes = append(changes, cs...)
			return nil
		}))
		a := gocTag{Code: new("a"), Name: "a"}
		if created, err := rdb.Insert(&a).OnConflict(gocTagCode).GetOrCreate(ctx); err != nil || !created {
			t.Fatalf("insert: created %v, %v", created, err)
		}
		if len(changes) != 1 || changes[0].Op != velox.OpInsert || changes[0].Key != a.ID {
			t.Fatalf("changes after the insert: %+v; want the insert of %d", changes, a.ID)
		}
		if created, err := rdb.Insert(&gocTag{Code: new("a"), Name: "again"}).OnConflict(gocTagCode).GetOrCreate(ctx); err != nil || created {
			t.Errorf("found: created %v, %v", created, err)
		}
		gocTagHook = func(next velox.Mutator) velox.Mutator {
			return velox.MutateFunc(func(ctx context.Context, m *velox.Mutation) error {
				gocTagHook = nil
				if _, err := tg.direct.ExecContext(ctx, rebind(tg.d, "INSERT INTO goc_tags (code, name) VALUES (?, ?)"), "b", "theirs"); err != nil {
					return err
				}
				return next.Mutate(ctx, m)
			})
		}
		b := gocTag{Code: new("b"), Name: "mine"}
		if created, err := rdb.Insert(&b).OnConflict(gocTagCode).GetOrCreate(ctx); err != nil || created || b.Name != "theirs" {
			t.Errorf("kept: created %v, %+v, %v; want their row", created, b, err)
		}
		if len(changes) != 1 {
			t.Errorf("changes: %+v; want only the first insert's", changes)
		}
	}, withGocTagHook)
}
