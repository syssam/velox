package velox

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

type other struct{ ID int64 }

func TestMetaOnceBuildsOnce(t *testing.T) {
	var o MetaOnce[other]
	calls := 0
	desc := func() Descriptor[other] {
		calls++
		return Descriptor[other]{Table: "other", Columns: []ColumnDescriptor{{Field: "ID", Name: "id"}}, PrimaryKey: []int{0},
			FieldPtr: func(x *other, i int) any { return &x.ID }}
	}
	a, b := o.Load(desc), o.Load(desc)
	if calls != 1 || a != b || a.d.Err != nil || a.d.Info.Table != "other" {
		t.Fatalf("calls %d, same %v, meta %+v", calls, a == b, a)
	}
}

// A build that fails is kept, as one that succeeds is: the descriptor runs
// once, and every Load returns its Meta, with the error.
func TestMetaOnceKeepsFailure(t *testing.T) {
	var bad MetaOnce[other]
	n := 0
	fail := func() Descriptor[other] { n++; panic("broken") }
	c, d := bad.Load(fail), bad.Load(fail)
	if c != d || n != 1 || c.d.Err == nil || !strings.Contains(c.d.Err.Error(), "broken") || c.d.Info != nil {
		t.Fatalf("built %d times, same %v, meta %+v", n, c == d, c)
	}
}

// panicking's Policy panics, counting its calls.
type panicking struct{ calls *int }

func (p panicking) Policy() Policy {
	*p.calls++
	panic("broken")
}

// A panic in the Policy, Hooks or Interceptors of a Descriptor's Schema
// becomes the entity's *SchemaError, and is kept.
func TestMetaOnceKeepsBindingPanic(t *testing.T) {
	var o MetaOnce[other]
	calls := 0
	desc := func() Descriptor[other] {
		return Descriptor[other]{Table: "other", Columns: []ColumnDescriptor{{Field: "ID", Name: "id"}}, PrimaryKey: []int{0},
			Schema:   panicking{&calls},
			FieldPtr: func(x *other, i int) any { return &x.ID }}
	}
	m := o.Load(desc)
	if _, ok := errors.AsType[*SchemaError](m.d.Err); !ok || !strings.Contains(m.d.Err.Error(), "Policy() panicked: broken") || m.d.Info != nil {
		t.Fatalf("the first build: %v, info %v", m.d.Err, m.d.Info)
	}
	if again := o.Load(desc); again != m || calls != 1 {
		t.Fatalf("calls %d, same %v", calls, again == m)
	}
}

// Show is the value a pointer points to, or nil.
func TestShow(t *testing.T) {
	n := 5
	if got := Show(&n); got != 5 {
		t.Errorf("Show(&5) = %v", got)
	}
	if got := Show[int](nil); got != nil {
		t.Errorf("Show(nil) = %v", got)
	}
}

func TestColumnTypeIsTheFieldsType(t *testing.T) {
	info, err := loadDescriptor(orderedDescriptor())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range info.Columns {
		f, ok := reflect.TypeFor[ordered]().FieldByName(c.Field)
		if !ok {
			t.Fatalf("ordered has no field %s", c.Field)
		}
		if _, isType := c.Type.(reflect.Type); !isType {
			t.Errorf("%s: Type is a %T, not a reflect.Type", c.Field, c.Type)
		}
		if GoType(c) != f.Type {
			t.Errorf("%s: GoType %v, want %v", c.Field, GoType(c), f.Type)
		}
	}
}

// TestDescriptorEntityInfo checks what a Descriptor's literals become in the EntityInfo. The names, the table and the keys
// are the Descriptor's own; velox derives none of them.
func TestDescriptorEntityInfo(t *testing.T) {
	info, err := loadDescriptor(orderedDescriptor())
	if err != nil {
		t.Fatal(err)
	}
	if info.Name != "velox.ordered" || info.Table != "orders" {
		t.Errorf("name %q table %q", info.Name, info.Table)
	}
	var names []string
	for _, c := range info.Columns {
		names = append(names, c.Name)
	}
	if want := []string{"created_at", "updated_at", "id", "tenant_id", "order_code", "total", "ship_at"}; !slices.Equal(names, want) {
		t.Errorf("columns %v, want %v", names, want)
	}
	for i, c := range info.Columns {
		if c.Nullable != (c.Field == "ShipAt") {
			t.Errorf("column %d (%s) nullable = %v", i, c.Field, c.Nullable)
		}
	}
	if got := GoType(info.Columns[6]); got != reflect.TypeFor[*time.Time]() {
		t.Errorf("GoType(ship_at) = %v", got)
	}
	if got := GoType(ColumnInfo{}); got != nil {
		t.Errorf("GoType of a column without a type = %v, want nil", got)
	}
	total := info.Columns[5]
	if total.HasDefault {
		t.Errorf("total: %+v", total)
	}
	if code := info.Columns[4]; !code.HasDefault || code.Default != "none" {
		t.Errorf("code: %+v", code)
	}
	if info.Columns[1].UpdateDefault == nil {
		t.Error("the UpdateDefault of updated_at was not applied")
	}
	if !slices.Equal(info.PrimaryKey, []int{2}) {
		t.Errorf("primary key %v", info.PrimaryKey)
	}
	if want := []IndexInfo{{Columns: []int{3, 4}, Unique: true}}; !reflect.DeepEqual(info.Indexes, want) {
		t.Errorf("indexes %+v, want %+v", info.Indexes, want)
	}
	if i, ok := info.Column("order_code"); !ok || i != 4 {
		t.Errorf("Column(order_code) = %d, %v", i, ok)
	}
}
