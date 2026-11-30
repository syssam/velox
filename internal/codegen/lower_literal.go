package codegen

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/syssam/velox/plugin"
)

// literal writes f's literal Default as a Go literal of the element type
// elem. It returns "" for a Default that is not a literal on a bool, number,
// string or enum, which is read from the descriptor; !ok means it is wrong.
func (s *entState) literal(f *Field, elem string, at loc) (lit string, ok bool) {
	raw := string(f.Default)
	conv := func(l string) string {
		if f.GoType != nil || elem != f.Type {
			return elem + "(" + l + ")"
		}
		return l
	}
	switch {
	case f.Type == "bool":
		var v bool
		if json.Unmarshal(f.Default, &v) != nil {
			s.fail(at, "its Default %s is not a bool", raw)
			return "", false
		}
		return conv(strconv.FormatBool(v)), true
	case numeric[f.Type]:
		if !fits(f.Type, raw) {
			s.fail(at, "its Default %s is not a %s", raw, f.Type)
			return "", false
		}
		return elem + "(" + raw + ")", true
	case f.Type == "string", f.Type == "enum":
		var v string
		if json.Unmarshal(f.Default, &v) != nil {
			s.fail(at, "its Default %s is not a string", raw)
			return "", false
		}
		if f.Type == "enum" && f.GoType == nil {
			for _, en := range f.Enums {
				if en.Value == v {
					return elem + plugin.GoName(en.Name), true
				}
			}
			s.fail(at, "its Default %s is not one of the enum values", raw)
			return "", false
		}
		q := strconv.Quote(v)
		if f.GoType != nil {
			q = elem + "(" + q + ")"
		}
		return q, true
	}
	return "", true
}

// sliceLiteral is the Go literal of the JSON array raw as a value of elem,
// when elem is a slice of bool, number or string ([]string{"new"}), and "" for
// any other default, which is decoded from JSON. A call makes a new slice, so
// no two rows share one.
func sliceLiteral(raw []byte, elem string) string {
	t, ok := strings.CutPrefix(elem, "[]")
	if !ok {
		return ""
	}
	switch {
	case t == "bool", t == "string", numeric[t]:
	default:
		return ""
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil || items == nil {
		return ""
	}
	lits := make([]string, len(items))
	for i, it := range items {
		switch t {
		case "bool":
			var v bool
			if json.Unmarshal(it, &v) != nil {
				return ""
			}
			lits[i] = strconv.FormatBool(v)
		case "string":
			var v string
			if json.Unmarshal(it, &v) != nil {
				return ""
			}
			lits[i] = strconv.Quote(v)
		default:
			if !fits(t, string(it)) {
				return ""
			}
			lits[i] = string(it)
		}
	}
	return elem + "{" + strings.Join(lits, ", ") + "}"
}

// compact is the JSON raw without insignificant white space.
func compact(raw []byte) string {
	var b bytes.Buffer
	if json.Compact(&b, raw) != nil {
		return string(raw)
	}
	return b.String()
}

// fits reports whether the JSON number raw is a value of the number type t:
// an integer in its range (no sign on an unsigned type), or a float that does
// not overflow.
func fits(t, raw string) bool {
	bits := 64
	if n := strings.TrimLeft(t, "uinfloat"); n != "" {
		bits, _ = strconv.Atoi(n)
	}
	var err error
	switch {
	case strings.HasPrefix(t, "float"):
		_, err = strconv.ParseFloat(raw, bits)
	case strings.HasPrefix(t, "u"):
		_, err = strconv.ParseUint(raw, 10, bits)
	default:
		_, err = strconv.ParseInt(raw, 10, bits)
	}
	return err == nil
}

// base is the Go type of the values a field's Validate functions take: the
// builder's, whatever the field's Go type is.
func base(f *Field) string {
	switch {
	case f.Type == "bool", numeric[f.Type], f.Type == "string":
		return f.Type
	case f.Type == "bytes":
		return "[]byte"
	}
	return ""
}

// unset is the condition on x, the value of the Optional value field f of
// the Go type elem, that means it is unset: its zero value. It is "" for a
// type whose zero value cannot be told by ==.
func unset(f *Field, elem string) string {
	switch {
	case f.Type == "bytes":
		return "len(x) == 0"
	case f.Type == "time":
		return "x.IsZero()"
	case f.Type == "bool":
		return "!x"
	case numeric[f.Type]:
		return "x == 0"
	case f.Type == "string", f.Type == "enum":
		return `x == ""`
	case f.Type == "uuid":
		return "x == *new(" + elem + ")"
	}
	return ""
}
