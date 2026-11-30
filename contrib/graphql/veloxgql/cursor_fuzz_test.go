package veloxgql_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"testing"
	"unicode/utf8"

	"github.com/syssam/velox/contrib/graphql/veloxgql"
)

// FuzzDecodeCursor: DecodeCursor never panics, and fails only with
// ErrBadCursor. A cursor it decodes encodes, and decodes again to itself.
// A cursor EncodeCursor writes from a type, a term and a key decodes to
// them, the values as JSON values.
func FuzzDecodeCursor(f *testing.F) {
	enc := func(doc string) string { return base64.RawURLEncoding.EncodeToString([]byte(doc)) }
	for _, s := range []string{
		"",
		"x",
		"====",
		enc(`{"v":1,"t":"User","o":[],"k":1}`),
		enc(`{"v":1,"t":"User","o":[{"f":"NAME","d":"ASC","v":"a"}],"k":"k"}`),
		enc(`{"v":1,"t":"User","o":[{"f":"N","d":"DESC","v":null},{"f":"M","d":"ASC","v":true}],"k":1e400}`),
		enc(`{"v":1,"t":"User","o":[{"f":"N","d":"desc","v":1}],"k":1}`),
		enc(`{"v":2,"t":"User","o":[],"k":1}`),
		enc(`{"v":1,"t":"User","o":[],"k":{}}`),
		enc(`{"v":1,"t":"User","o":[],"k":1} {}`),
		enc(`{"v":1,"t":"User","o":[],"k":1,"x":0}`),
		enc(`{"v":1,"t":"é\ud800","o":[],"k":"\xff"}`),
		enc(`[]`),
		enc(`{"v":1,"t":"User","o":null,"k":1}`),
	} {
		f.Add(s, "User", "NAME", "v", int64(7), false)
	}
	f.Add("", "", "", "", int64(0), true)
	f.Add("", "Ty<pe>", "F&\"", "\x00é", int64(-1)<<63, true)
	f.Fuzz(func(t *testing.T, s, typ, field, val string, key int64, desc bool) {
		c, err := veloxgql.DecodeCursor(s)
		switch {
		case err != nil && !errors.Is(err, veloxgql.ErrBadCursor):
			t.Fatalf("DecodeCursor(%q): %v, not ErrBadCursor", s, err)
		case err == nil:
			again := roundTrip(t, c)
			if !reflect.DeepEqual(again, c) {
				t.Fatalf("DecodeCursor(%q) = %#v, and after EncodeCursor %#v", s, c, again)
			}
		}

		if typ == "" || field == "" || !utf8.ValidString(typ) || !utf8.ValidString(field) || !utf8.ValidString(val) {
			return // EncodeCursor refuses an empty one; JSON replaces invalid UTF-8
		}
		dir := veloxgql.OrderDirectionAsc
		if desc {
			dir = veloxgql.OrderDirectionDesc
		}
		in := veloxgql.Cursor{Type: typ, Terms: []veloxgql.CursorTerm{{Field: field, Direction: dir, Value: val}}, Key: key}
		want := veloxgql.Cursor{Type: typ, Terms: []veloxgql.CursorTerm{{Field: field, Direction: dir, Value: val}}, Key: json.Number(strconv.FormatInt(key, 10))}
		if got := roundTrip(t, in); !reflect.DeepEqual(got, want) {
			t.Fatalf("%#v encodes and decodes to %#v, want %#v", in, got, want)
		}
	})
}

// roundTrip is c encoded and decoded.
func roundTrip(t *testing.T, c veloxgql.Cursor) veloxgql.Cursor {
	t.Helper()
	s, err := veloxgql.EncodeCursor(c)
	if err != nil {
		t.Fatalf("EncodeCursor(%#v): %v", c, err)
	}
	got, err := veloxgql.DecodeCursor(s)
	if err != nil {
		t.Fatalf("DecodeCursor(EncodeCursor(%#v)) = %q: %v", c, s, err)
	}
	return got
}
