package engine

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
	"unsafe"
)

// level is an enum as velox-gen writes one: Values lists its values.
type level string

func (level) Values() []string { return []string{"low", "high"} }

// TestFactoryValue: each column gets a value of its type that passes its
// validators, the first candidate that does; a column no candidate passes,
// and a type the factory does not make whose zero value fails, are errors
// naming the field.
func TestFactoryValue(t *testing.T) {
	cols := []struct {
		field string
		typ   reflect.Type
	}{
		{"Code", reflect.TypeFor[string]()},    // 0: only letters pass
		{"Level", reflect.TypeFor[level]()},    // 1: "low" fails
		{"Small", reflect.TypeFor[int8]()},     // 2
		{"Count", reflect.TypeFor[uint16]()},   // 3
		{"Ratio", reflect.TypeFor[float32]()},  // 4
		{"On", reflect.TypeFor[bool]()},        // 5: false fails
		{"Blob", reflect.TypeFor[[]byte]()},    // 6
		{"ID", reflect.TypeFor[[16]byte]()},    // 7
		{"At", reflect.TypeFor[time.Time]()},   // 8
		{"Other", reflect.TypeFor[struct{}]()}, // 9: zero passes, left as is
		{"Never", reflect.TypeFor[string]()},   // 10: nothing passes
		{"Opaque", reflect.TypeFor[[]int]()},   // 11: zero fails
	}
	in := &EntityInfo{Name: "x.T"}
	for _, c := range cols {
		in.Columns = append(in.Columns, ColumnInfo{Field: c.field, SchemaName: strings.ToLower(c.field), Type: c.typ})
	}
	SetInfoCheck(in, func(col int, v any) error {
		switch col {
		case 0:
			if strings.Trim(v.(string), "abcdefghijklmnopqrstuvwxyz") != "" {
				return errors.New("letters only")
			}
		case 1:
			if v.(level) == "low" {
				return errors.New("not low")
			}
		case 5:
			if !v.(bool) {
				return errors.New("must be on")
			}
		case 10:
			return errors.New("never")
		case 11:
			if v.([]int) == nil {
				return errors.New("required")
			}
		}
		return nil
	})
	for col := range 10 {
		v, err := factoryValue(in, col)
		if err != nil {
			t.Fatalf("factoryValue(%s) failed unexpectedly: %v", cols[col].field, err)
		}
		if col == 9 {
			if v != nil {
				t.Errorf("factoryValue(Other) = %v, want nil: left as it is", v)
			}
			continue
		}
		if reflect.TypeOf(v) != cols[col].typ || reflect.ValueOf(v).IsZero() && col != 5 {
			t.Errorf("factoryValue(%s) = %#v, want a non-zero %v", cols[col].field, v, cols[col].typ)
		}
	}
	if v, _ := factoryValue(in, 1); v != level("high") {
		t.Errorf("factoryValue(Level) = %v, want high", v)
	}
	if v, _ := factoryValue(in, 5); v != true {
		t.Errorf("factoryValue(On) = %v, want true", v)
	}
	for _, col := range []int{10, 11} {
		if _, err := factoryValue(in, col); err == nil || !strings.Contains(err.Error(), cols[col].field) {
			t.Errorf("factoryValue(%s) = %v, want an error naming the field", cols[col].field, err)
		}
	}
}

// TestLetters: n in base 26 of a to z, distinct for each n.
func TestLetters(t *testing.T) {
	for n, want := range map[int64]string{1: "a", 26: "z", 27: "aa", 52: "az", 703: "aaa"} {
		if got := letters(n); got != want {
			t.Errorf("letters(%d) = %q, want %q", n, got, want)
		}
	}
}

// TestFillReplacesProvisional: a hook's Fill replaces a value the factory
// filled before the hooks, as it fills a zero column, and a later Fill then
// keeps the first hook's value.
func TestFillReplacesProvisional(t *testing.T) {
	type row struct{ Org string }
	in := &EntityInfo{Name: "x.T", Columns: []ColumnInfo{
		{Field: "Org", Name: "org", SchemaName: "org", Type: reflect.TypeFor[string](), val: reflect.TypeFor[string](), off: unsafe.Offsetof(row{}.Org)},
	}}
	r := row{Org: "org-1"}
	provisional := []int{0}
	mu := &MutationState{Op: OpInsert, In: in, Rows: []unsafe.Pointer{unsafe.Pointer(&r)}, provisional: &provisional}
	if err := mu.fill(`Fill("org"`, 0, "seven"); err != nil {
		t.Fatal(err)
	}
	if err := mu.fill(`Fill("org"`, 0, "eight"); err != nil {
		t.Fatal(err)
	}
	if r.Org != "seven" || len(provisional) != 0 {
		t.Errorf("Fill(seven), Fill(eight) on a provisional column = %q, provisional %v, want %q, none", r.Org, provisional, "seven")
	}
}

// TestFactoryParentCycle: a new row of an entity already being made, a cycle
// of required relations, is an error naming the column to set, and nothing
// is inserted.
func TestFactoryParentCycle(t *testing.T) {
	a := &EntityInfo{Name: "x.A", Columns: []ColumnInfo{{Field: "ID"}, {Field: "BID"}}}
	b := &EntityInfo{Name: "x.B"}
	ctx := context.WithValue(context.Background(), factoryKey{}, factory{chain: []*EntityInfo{b}})
	_, err := factoryParent(ctx, nil, a, Link{Name: "b", Target: b, OwnerCol: 1})
	if err == nil || !strings.Contains(err.Error(), "give BID a value") {
		t.Errorf("factoryParent() in a cycle = %v, want an error naming BID", err)
	}
}
