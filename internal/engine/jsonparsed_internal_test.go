package engine

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// parsedTexts are texts near the forms jsonNumberText and jsonTimeText
// match: valid ones with each character replaced by a few others, cut short
// and lengthened, and the days around the ends of months and leap days of
// years that are and are not leap years.
func parsedTexts() []string {
	var out []string
	for _, b := range []string{
		"2026-03-01T10:00:00+08:00", "2024-02-29T23:59:59.123456789Z", "1999-12-31T00:00:00.5-14:59",
		"10", "-2.5", "1e3", "0.25E-07", "123456789012345678901234567890",
	} {
		out = append(out, b)
		for i := range len(b) {
			for _, c := range "0912345+-.:TZtze \n" {
				out = append(out, b[:i]+string(c)+b[i+1:])
			}
			out = append(out, b[:i], b[:i]+"0"+b[i:])
		}
	}
	for _, y := range []string{"0999", "1000", "1200", "1900", "2000", "2023", "2024", "2100", "2400", "9996", "9999"} {
		for m := range 14 {
			for _, d := range []string{"00", "01", "28", "29", "30", "31", "32"} {
				out = append(out, y+"-"+strconv.Itoa(100 + m)[1:]+"-"+d+"T12:00:00Z")
			}
		}
	}
	for _, h := range []string{"00", "09", "10", "14", "15", "19", "20", "23", "24"} {
		out = append(out, "2026-03-01T"+h+":59:59Z", "2026-03-01T12:00:00+"+h+":00", "2026-03-01T12:00:00-"+h+":59")
	}
	return append(out, "-0", "1e99", "1e100", "1e-99", "1E+05", strings.Repeat("9", 200), strings.Repeat("9", 201), "Infinity", "0x10", `"1"`)
}

// timeRef reports whether jsonTimeText should match s, by Go's RFC 3339
// parser and the rule's own limits, written apart from the expression: an
// upper-case T and Z, no space or line break, a year from 1000, an offset
// within ±14:59 and a fraction of one to nine digits.
func timeRef(s string) bool {
	_, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || len(s) < 20 || s[10] != 'T' || strings.ContainsAny(s, "tz \n") || s[0] == '0' {
		return false
	}
	zone := "Z"
	if !strings.HasSuffix(s, "Z") {
		if zone = s[len(s)-6:]; zone[1:3] > "14" {
			return false
		}
	}
	frac := s[19 : len(s)-len(zone)]
	return frac == "" || len(frac) >= 2 && len(frac) <= 10
}

// TestJSONParsedText: the guards of JSONKindTextNumber and JSONKindTextTime
// on PostgreSQL and MySQL, a regular expression and a length or the last
// date, match a text exactly when Go reads it: as JSON's number grammar,
// and as time.Parse reads RFC 3339, within the documented limits. The
// expressions use only what RE2, PostgreSQL's and ICU's (MySQL's) forms
// read alike, and no "?", backslash, quote or @ (jsonParsed's marker).
func TestJSONParsedText(t *testing.T) {
	num, tm := regexp.MustCompile(jsonNumberText), regexp.MustCompile(jsonTimeText)
	for _, re := range []string{jsonNumberText, jsonTimeText} {
		if strings.ContainsAny(re, `?\'@`) {
			t.Errorf("%s holds a ?, a backslash, a quote or an @", re)
		}
	}
	numberRef := func(s string) bool {
		if s == "" || len(s) > 200 || !json.Valid([]byte(s)) || strings.Trim(s, "-+.0123456789eE") != "" {
			return false
		}
		if i := strings.IndexAny(s, "eE"); i >= 0 && len(strings.TrimLeft(s[i+1:], "+-")) > 2 {
			return false
		}
		_, err := strconv.ParseFloat(s, 64)
		return err == nil
	}
	nums, times := 0, 0
	for _, s := range parsedTexts() {
		if got, want := num.MatchString(s) && len(s) <= 200, numberRef(s); got != want {
			t.Errorf("number %q: matched %v, want %v", s, got, want)
		} else if got {
			nums++
		}
		if got, want := tm.MatchString(s), timeRef(s); got != want {
			t.Errorf("time %q: matched %v, want %v", s, got, want)
		} else if got {
			times++
		}
	}
	if nums < 30 || times < 100 {
		t.Errorf("%d numbers and %d times matched: too few valid texts", nums, times)
	}
}

// TestParseTextTime: ParseTextTime reads the texts that timeRef, written
// apart from jsonTimeText, and jsonTimeText itself accept, but those of the
// date 9999-12-31, as the instant Go's RFC 3339 parser gives, in UTC and to
// the nanosecond. That every dialect's SQL reads the same texts is
// TestJSONTextParsedParity's.
func TestParseTextTime(t *testing.T) {
	extra := []string{"9999-12-31T00:00:00Z", "9999-12-30T23:59:59.999999999-14:59", "1000-01-01T00:00:00+14:59",
		"2026-04-01T00:00:01.1234567Z", "2026-03-01T02:00:00.1234567890Z", "2026-03-01T10:00:00+08:00"}
	read := 0
	re := regexp.MustCompile(jsonTimeText)
	for _, s := range append(parsedTexts(), extra...) {
		got, ok := ParseTextTime(s)
		if want := timeRef(s) && !strings.HasPrefix(s, jsonTimeLastDate); ok != want {
			t.Errorf("%q: read %v, want %v", s, ok, want)
			continue
		}
		if sql := re.MatchString(s) && !strings.HasPrefix(s, jsonTimeLastDate); ok != sql {
			t.Errorf("%q: read %v, the SQL's expression %v", s, ok, sql)
		}
		if !ok {
			continue
		}
		read++
		ref, err := time.Parse(time.RFC3339Nano, s)
		if err != nil || !got.Equal(ref) || got.Location() != time.UTC {
			t.Errorf("%q: %v, want %v in UTC (%v)", s, got, ref, err)
		}
	}
	if read < 100 {
		t.Errorf("%d texts read: too few valid texts", read)
	}
	want := time.Date(2026, 4, 1, 0, 0, 7, 765432100, time.UTC)
	if got, ok := ParseTextTime("2026-04-01T05:30:07.7654321+05:30"); !ok || !got.Equal(want) {
		t.Errorf("an offset's time: %v %v, want %v", got, ok, want)
	}
}

// TestTextTimeArgSQL: on PostgreSQL a JSONKindTextTime comparison casts its
// argument from text whatever the value's type, so the render cache's SQL
// for the condition does not depend on the value: a time.Time is written
// as its text, moved within textTimeMin and textTimeMax, and another value
// is bound as it is. MySQL and SQLite bind a time.Time, moved alike.
func TestTextTimeArgSQL(t *testing.T) {
	doc, _ := containInfos()
	sel := func(v any) *Statement {
		n := JSONNode(1, JSONPath{Kind: JSONKindTextTime, Keys: []string{"t"}}, Node{Op: OpEQ, V: v})
		return &Statement{Op: OpSelect, Entity: doc, Columns: []int{0}, Where: []Predicate{NewPredicate(n)}}
	}
	at := time.Date(2026, 4, 1, 0, 0, 1, 123456700, time.UTC)
	var first string
	for i, c := range []struct {
		v, arg any
	}{
		{at, "2026-04-01T00:00:01.1234567Z"},
		{time.Date(-5, 1, 1, 0, 0, 0, 0, time.UTC), "0001-01-02T00:00:00Z"},
		{time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC), "9999-12-31T23:59:59Z"},
		{"2026-04-01T00:00:01Z", "2026-04-01T00:00:01Z"},
	} {
		text, args, err := RenderStmt(Postgres, sel(c.v))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(text, " = CAST(CAST($5 AS text) AS timestamptz)") {
			t.Errorf("%v: %s", c.v, text)
		}
		if i == 0 {
			first = text
		} else if text != first {
			t.Errorf("%v: the SQL differs from a time's:\n%s\n%s", c.v, text, first)
		}
		if got := args[len(args)-1]; got != c.arg {
			t.Errorf("%v: bound %#v, want %#v", c.v, got, c.arg)
		}
	}
	for _, d := range []Dialect{MySQL, SQLite} {
		_, args, err := RenderStmt(d, sel(time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)))
		if err != nil {
			t.Fatal(err)
		}
		if got := args[len(args)-1]; got != textTimeMax {
			t.Errorf("%v: bound %v, want %v", d, got, textTimeMax)
		}
	}
}

// FuzzParseTextTime: ParseTextTime reads a text exactly when the SQL's
// expression, jsonTimeText, matches it and its date is not
// jsonTimeLastDate, and then as the instant time.Parse gives, in UTC.
func FuzzParseTextTime(f *testing.F) {
	for _, s := range parsedTexts() {
		f.Add(s)
	}
	re := regexp.MustCompile(jsonTimeText)
	f.Fuzz(func(t *testing.T, s string) {
		got, ok := ParseTextTime(s)
		if want := re.MatchString(s) && !strings.HasPrefix(s, jsonTimeLastDate); ok != want {
			t.Fatalf("%q: read %v, the SQL's expression %v", s, ok, want)
		}
		if !ok {
			return
		}
		ref, err := time.Parse(time.RFC3339Nano, s)
		if err != nil || !got.Equal(ref) || got.Location() != time.UTC {
			t.Fatalf("%q: %v, want %v in UTC (%v)", s, got, ref, err)
		}
	})
}
