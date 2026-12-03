package veloxtest_test

import (
	"context"
	"testing"

	"github.com/syssam/velox/internal/testmodel"
	"github.com/syssam/velox/internal/testmodel/actor"
	"github.com/syssam/velox/veloxtest"
)

// TestCreateMakesTheRequiredParent: a Line, whose Sample is required, gets a
// new Sample, whose NOT NULL columns are filled; the Sample's optional
// relation and nullable columns stay unset.
func TestCreateMakesTheRequiredParent(t *testing.T) {
	ctx := context.Background()
	db := veloxtest.Open(t, "sqlite", "", schemas)
	line := veloxtest.Create[testmodel.Line](t, ctx, db)
	if line.ID == 0 || line.SampleID == 0 {
		t.Fatalf("Create[Line]() = %+v, want a key and a SampleID", line)
	}
	s, err := db.Query[testmodel.Sample]().Where(testmodel.Samples.ID.EQ(line.SampleID)).One(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s.Name == "" || s.Status == "" || s.Price == 0 || s.Score == 0 || s.When.IsZero() || len(s.Blob) == 0 {
		t.Errorf("Create[Line]() made Sample %+v, want every NOT NULL column filled", s)
	}
	if s.ParentID != nil || s.Prev != nil || s.Ratio != nil || s.MaybeWhen != nil {
		t.Errorf("Create[Line]() made Sample %+v, want its nullable columns and optional parent unset", s)
	}
}

// TestCreateKeepsSetters: a setter's value is stored, zero or not, and the
// columns it names are not filled.
func TestCreateKeepsSetters(t *testing.T) {
	ctx := context.Background()
	db := veloxtest.Open(t, "sqlite", "", schemas)
	S := testmodel.Samples
	s := veloxtest.Create(t, ctx, db, S.Name.Set("mine"), S.Score.Set(0))
	if s.Name != "mine" || s.Score != 0 {
		t.Errorf("Create(Name.Set(%q), Score.Set(0)) = Name %q, Score %d, want %q, 0", "mine", s.Name, s.Score, "mine")
	}
	if s.Price == 0 {
		t.Errorf("Create(Name.Set(%q), Score.Set(0)).Price = 0, want a generated value", "mine")
	}
	line := veloxtest.Create(t, ctx, db, testmodel.Lines.SampleID.Set(s.ID))
	if line.SampleID != s.ID {
		t.Errorf("Create(SampleID.Set(%d)).SampleID = %d, want %d", s.ID, line.SampleID, s.ID)
	}
	if n, err := db.Query[testmodel.Sample]().Count(ctx); err != nil || n != 1 {
		t.Errorf("Count() of samples = %d, %v, want 1: Create with SampleID set made another", n, err)
	}
}

// TestCreateUnderHooks: a scoped Ticket takes its org_id and created_by from
// its hooks' Fill, not a generated value; its hook that refuses an empty title
// sees a generated one; its required Invoice is made in the same
// organization; and a second Ticket gets another title under the unique
// (org_id, title) index.
func TestCreateUnderHooks(t *testing.T) {
	db := veloxtest.Open(t, "sqlite", "", schemas)
	ctx := actor.WithUser(actor.Org.With(context.Background(), 7), "admin")
	a := veloxtest.Create[testmodel.Ticket](t, ctx, db)
	b := veloxtest.Create[testmodel.Ticket](t, ctx, db)
	if a.OrgID != 7 || a.CreatedBy != "admin" || a.Title == "" || a.Owner == "" {
		t.Errorf("Create[Ticket]() = OrgID %d, CreatedBy %q, Title %q, Owner %q, want 7, %q, and a title and owner", a.OrgID, a.CreatedBy, a.Title, a.Owner, "admin")
	}
	if a.Title == b.Title {
		t.Errorf("Create[Ticket]() twice = Title %q, %q, want different titles", a.Title, b.Title)
	}
	inv, err := db.Query[testmodel.Invoice]().Where(testmodel.Invoices.ID.EQ(a.InvoiceID)).One(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if inv.OrgID != 7 || inv.Number == "" {
		t.Errorf("Create[Ticket]() made Invoice with OrgID %d, Number %q, want 7 and a number", inv.OrgID, inv.Number)
	}
}

// TestCreateFails: an insert the policy refuses fails the test, with the
// error.
func TestCreateFails(t *testing.T) {
	db := veloxtest.Open(t, "sqlite", "", schemas)
	ft := &fatalT{TB: t}
	func() {
		defer func() { _ = recover() }()
		veloxtest.Create[testmodel.Ticket](ft, context.Background(), db) // no organization
	}()
	if ft.msg == "" {
		t.Fatal("Create[Ticket]() with no organization in the context did not fail the test, want a failure")
	}
}

// fatalT records Fatalf instead of ending the test, then stops the caller.
type fatalT struct {
	testing.TB
	msg string
}

func (f *fatalT) Helper() {}

func (f *fatalT) Fatalf(format string, args ...any) {
	f.msg = format
	panic(f)
}

// TestCreateSkipsVias: a Deployment, whose environment is required and
// whose live_environment is a to-one Via of that edge, gets one new
// Environment, through the declared edge, in one new Project.
func TestCreateSkipsVias(t *testing.T) {
	ctx := context.Background()
	db := veloxtest.Open(t, "sqlite", "", schemas)
	d := veloxtest.Create[testmodel.Deployment](t, ctx, db)
	if d.EnvironmentID == 0 {
		t.Fatalf("Create[Deployment]() = %+v, want an EnvironmentID", d)
	}
	if n, err := db.Query[testmodel.Environment]().Count(ctx); err != nil || n != 1 {
		t.Errorf("Create[Deployment]() made %d environments, %v, want 1", n, err)
	}
	if n, err := db.Query[testmodel.Project]().Count(ctx); err != nil || n != 1 {
		t.Errorf("Create[Deployment]() made %d projects, %v, want 1", n, err)
	}
}
