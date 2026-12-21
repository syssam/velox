package gqlgenx

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

// gqlScalar is a custom scalar of unexported fields that gqlgen writes with
// MarshalGQL.
type gqlScalar struct{ s string }

func (g gqlScalar) MarshalGQL(w io.Writer) { _, _ = io.WriteString(w, `"`+g.s+`"`) }

// jsonScalar is one that writes itself with MarshalJSON.
type jsonScalar struct{ s string }

func (j jsonScalar) MarshalJSON() ([]byte, error) { return json.Marshal(j.s) }

// TestValueBytesBypasses: what MaxResponseBytes(4096) let through. A
// Map scalar nested ten levels deep spent maxSizedDepth on its interfaces
// and counted 0; a list of numbers, bools or empty strings counted 0 though
// each element writes at least a byte; and a custom scalar of unexported
// fields counted 0 whatever it wrote.
func TestValueBytesBypasses(t *testing.T) {
	big := strings.Repeat("x", 20<<10)
	nested := any(big)
	for range 10 {
		nested = map[string]any{"k": nested}
	}
	const n = 10 << 10
	for name, c := range map[string]struct {
		v    any
		want int64
	}{
		"nested map":        {nested, 20 << 10},
		"int64 list":        {make([]int64, n), n},
		"bool list":         {make([]bool, n), n},
		"empty strings":     {make([]string, n), n},
		"MarshalGQL scalar": {gqlScalar{big}, 20 << 10},
		"MarshalJSON":       {jsonScalar{big}, 20 << 10},
	} {
		if got := valueBytes(c.v); got < c.want {
			t.Errorf("%s: valueBytes = %d, want at least %d", name, got, c.want)
		}
	}
	// A time is a few bytes: it is not marshalled to be counted.
	if got := valueBytes(time.Now()); got != 0 {
		t.Errorf("a time: %d, want 0", got)
	}
}
