package gqlgenx

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/syssam/velox/contrib/graphql/veloxgql"
)

// TestValueBytesLists: a nullable list, a pointer to a list and a list of
// Bytes or JSON count their elements, and a byte for each element, its
// separator; a list of numbers its elements' bytes, and a nil 0.
func TestValueBytesLists(t *testing.T) {
	a, b := "ab", `c"`
	type row struct{ S string }
	type name string
	for _, c := range []struct {
		v    any
		want int64
	}{
		{[]*string{&a, nil, &b}, 2 + 3 + 3},
		{&[]string{a, b}, 2 + 3 + 2},
		{[]veloxgql.Bytes{{1, 2, 3}, {4}}, 4 + 4 + 2},
		{[]veloxgql.JSON{veloxgql.JSON(`{"a":1}`), veloxgql.JSON(`[]`)}, 7 + 2 + 2},
		{&veloxgql.JSON{'1', '2'}, 2},
		{[]name{"xyz"}, 3 + 1},
		{(*[]string)(nil), 0},
		{[]*row{{S: "abc"}}, 3 + 1},
		{[]int{1, 2}, 2},
		{json.RawMessage(`{"a":1}`), 7},
		{[]json.RawMessage{json.RawMessage(`[]`)}, 2 + 1},
		{selfList{selfList{}}, 1},
		{selfPtr(nil), 0},
	} {
		if got := valueBytes(c.v); got != c.want {
			t.Errorf("valueBytes(%#v) = %d, want %d", c.v, got, c.want)
		}
	}
}

// TestValueBytesComposites: a Map scalar's map[string]any, a []any and a
// struct count the strings they hold, where they counted 0.
func TestValueBytesComposites(t *testing.T) {
	big := strings.Repeat("x", 1<<20)
	type hidden struct {
		S string
		h string
	}
	for _, c := range []struct {
		v    any
		want int64
	}{
		{map[string]any{"a": big}, 1 + 1<<20},
		{[]any{big, 1, nil}, 1<<20 + 3},
		{struct{ S string }{big}, 1 << 20},
		{hidden{S: "ab", h: big}, 2},
		{[2]string{"a", "b"}, 2 + 2},
		{map[string]any{"m": map[string]any{"k": []any{"v"}}}, 3 + 1},
		{map[int]int{1: 2}, 0},
		{selfAny{}, 0},
	} {
		if got := valueBytes(c.v); got != c.want {
			t.Errorf("valueBytes(%T) = %d, want %d", c.v, got, c.want)
		}
	}
	deep := any("abc")
	for range 2 * maxSizedDepth {
		deep = []any{deep}
	}
	// Past maxSizedDepth the rest is counted as encoding/json writes it.
	if got := valueBytes(deep); got < int64(len(`"abc"`)) {
		t.Errorf("valueBytes past maxSizedDepth = %d, want the rest counted", got)
	}
}

// selfAny holds itself through an interface.
type selfAny struct{ A any }

// selfList and selfPtr hold themselves: sized ends at maxSizedDepth, where it
// recursed without end and overflowed the stack.
type (
	selfList []selfList
	selfPtr  *selfPtr
)

// TestDeferEndsTimeout: an operation's Timeout is let go of when its last
// response is out, which for @defer is a later one: done ran on the first
// alone, and with HasNext set it left the timer and its callback to the
// deadline, on a websocket as long as the connection.
func TestDeferEndsTimeout(t *testing.T) {
	e := &responseLimit{limits: veloxgql.Limits{Timeout: time.Hour}}
	ctx := context.WithValue(context.Background(), operationKey{}, new(operation))
	more, last := true, false
	fctx, r, done := e.operationResponse(ctx)
	done(&graphql.Response{HasNext: &more})
	if fctx.Err() != nil {
		t.Fatal("the first response ended the Timeout, with more to come")
	}
	_, r2, done2 := e.operationResponse(ctx)
	if r2 != r {
		t.Fatal("a later response is not the first one's")
	}
	done2(&graphql.Response{HasNext: &more})
	if fctx.Err() != nil {
		t.Fatal("a middle response ended the Timeout")
	}
	_, _, done3 := e.operationResponse(ctx)
	done3(&graphql.Response{HasNext: &last})
	if !errors.Is(fctx.Err(), context.Canceled) {
		t.Errorf("after the last response the Timeout's context is %v, want cancelled", fctx.Err())
	}
	if r.why.Load() != 0 {
		t.Errorf("letting go of it stopped the response: %d", r.why.Load())
	}
}
