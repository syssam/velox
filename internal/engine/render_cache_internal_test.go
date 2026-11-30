package engine

import (
	"reflect"
	"testing"
	"unsafe"
)

func TestFingerprintFormat(t *testing.T) {
	// SHA-256 of the empty string starts e3b0c44298fc1c14.
	if got := Fingerprint(""); got != "e3b0c44298fc1c14" {
		t.Errorf("fingerprint(\"\") = %s", got)
	}
}

// shapeKeyed are the Statement fields ShapeKey encodes. A bool or integer
// one is checked to change the key.
var shapeKeyed = []string{
	"Op", "Count", "Exists", "Distinct", "Aggregate", "Lock", "LockWait",
	"GroupBy", "Joins", "Each", "Project", "Columns", "Where", "OrderBy",
	"Limit", "Offset", "Set", "Rows", "Conflict", "Returning", "OrderValues",
	"recordState.recorded", "recordState.returnOld",
}

// shapeUnkeyed are the Statement fields ShapeKey leaves out, each with why
// the cached text does not depend on it.
var shapeUnkeyed = map[string]string{
	"Entity":                 "it keys the cache's outer map",
	"Writable":               "the scope turns it into Where conditions before rendering",
	"MaxRows":                "it bounds the rows read; the LIMIT velox derives from it is in Limit",
	"PolicyBypass":           "a reason for hooks and logs, not rendered",
	"Tx":                     "the transaction's TxInfo, for hooks",
	"Unbounded":              "checked before rendering (ErrUnbounded)",
	"AllRows":                "checked before rendering; the statement renders the same",
	"DryRun":                 "SQL(ctx) renders as a sent statement does",
	"InTx":                   "for hooks, not rendered",
	"Dialect":                "rendering takes the Dialect argument, which ShapeKey keys",
	"Tags":                   "read by the SQL comment, added after the cached text",
	"Caller":                 "read by the SQL comment, added after the cached text",
	"SQL":                    "rendering's output",
	"Fingerprint":            "rendering's output",
	"Args":                   "rendering's output",
	"Route":                  "set by the route stage, after rendering",
	"Result":                 "set by execution, after rendering",
	"ran":                    "set by execution, after rendering",
	"pin":                    "where a With load's reads go, after rendering",
	"iterCtx":                "Iter's context, checked when it runs",
	"recordState.softDelete": "a recording reads it; the update renders as any other",
	"recordState.unscoped":   "the scope reads it before rendering",
	"recordState.dflt":       "Get renders an insert with DEFAULT cells uncached",
	"recordState.keyed":      "read when the returned rows are matched, after rendering",
	"recordState.fill":       "read back after the insert, not rendered",
	"recordState.ret":        "scanned by; RETURNING renders from Returning",
	"upsertRows":             "checked after the upsert runs",
	"bidi":                   "checks a Rewrite hook's changes before rendering",
	"keep":                   "rendered only by defaultCell, under dflt, which renders uncached",
	"handed":                 "how Iter's rows are read, after rendering",
	"iter":                   "how the rows are read, after rendering",
	"loaded":                 "the scope reads it before rendering",
	"upsertPolicy":           "checked after the upsert runs",
	"patched":                "checked before rendering (CheckUpdateSet)",
	"columnRead":             "checked before rendering, with Distinct",
}

// statementFields names Statement's fields, an embedded struct's as
// "Embedded.field", with their values in st.
func statementFields(st *Statement) map[string]reflect.Value {
	out := map[string]reflect.Value{}
	var walk func(prefix string, v reflect.Value)
	walk = func(prefix string, v reflect.Value) {
		for i := range v.NumField() {
			f := v.Type().Field(i)
			fv := v.Field(i)
			fv = reflect.NewAt(fv.Type(), unsafe.Pointer(fv.UnsafeAddr())).Elem()
			if f.Anonymous && f.Type.Kind() == reflect.Struct {
				walk(prefix+f.Name+".", fv)
				continue
			}
			out[prefix+f.Name] = fv
		}
	}
	walk("", reflect.ValueOf(st).Elem())
	return out
}

// TestShapeKeyCoversStatement: every Statement field is either keyed by
// ShapeKey or listed with why the cached text does not depend on it. A new
// field fails this test until it is one or the other: ShapeKey mirrors the
// renderer by hand, and a field it misses would serve one shape's text for
// another. A keyed bool or integer field changes the key.
func TestShapeKeyCoversStatement(t *testing.T) {
	keyed := map[string]bool{}
	for _, name := range shapeKeyed {
		keyed[name] = true
		if _, both := shapeUnkeyed[name]; both {
			t.Errorf("%s is both keyed and unkeyed", name)
		}
	}
	fields := statementFields(&Statement{})
	for name := range fields {
		if !keyed[name] && shapeUnkeyed[name] == "" {
			t.Errorf("Statement.%s is neither keyed by ShapeKey nor in shapeUnkeyed with a reason", name)
		}
	}
	for name := range keyed {
		if _, ok := fields[name]; !ok {
			t.Errorf("shapeKeyed names %s, which Statement has not", name)
		}
	}
	for name := range shapeUnkeyed {
		if _, ok := fields[name]; !ok {
			t.Errorf("shapeUnkeyed names %s, which Statement has not", name)
		}
	}
	base := func() *Statement { return &Statement{Op: OpSelect, Entity: invInfo} }
	want := string(ShapeKey(nil, Postgres, base()))
	for _, name := range shapeKeyed {
		st := base()
		switch f := statementFields(st)[name]; f.Kind() {
		case reflect.Bool:
			f.SetBool(!f.Bool())
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			f.SetInt(f.Int() + 1)
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			f.SetUint(f.Uint() + 1)
		default:
			continue
		}
		if string(ShapeKey(nil, Postgres, st)) == want {
			t.Errorf("Statement.%s changed, and ShapeKey did not", name)
		}
	}
}
