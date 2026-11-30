package codegen

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/syssam/velox/internal/codegen/loadjson"
	"github.com/syssam/velox/plugin"
)

// checkWriter writes one field's case of Check's switch.
type checkWriter struct {
	s  *entState
	f  *Field
	o  *OutField
	at loc
	b  strings.Builder
}

// line writes one line of the case, indented by depth tabs.
func (w *checkWriter) line(depth int, format string, args ...any) {
	w.b.WriteString(strings.Repeat("\t", depth))
	fmt.Fprintf(&w.b, format, args...)
	w.b.WriteByte('\n')
}

// fail writes the return of a check that fails with msg.
func (w *checkWriter) fail(msg string) {
	w.s.useStd("errors", w.at)
	w.line(2, "return errors.New(%s)", strconv.Quote(msg))
}

// conv returns x as the type t, when its type is another.
func (w *checkWriter) conv(t string) string {
	if w.o.ElemType == t {
		return "x"
	}
	return t + "(x)"
}

// checks writes the case of Check's switch for f's column, when f has
// checks, an enum or validators.
func (s *entState) checks(e *Entity, f *Field, o *OutField, at loc) {
	if len(f.Checks) == 0 && f.Type != "enum" && f.Validators == 0 {
		return
	}
	w := &checkWriter{s: s, f: f, o: o, at: at}
	w.line(0, "case %sCol%s:", camel(s.out.Label), o.GoName)
	w.line(1, "x := v.(%s)", o.ElemType)
	if o.Unset != "" {
		// Optional: the zero value means unset, and unset is valid.
		w.line(1, "if %s {", o.Unset)
		w.line(2, "return nil")
		w.line(1, "}")
	}
	header := w.b.Len() // what is written past here is a check that can fail
	if f.Type == "enum" {
		w.enum()
	}
	for _, c := range f.Checks {
		w.check(c)
	}
	w.validators(e)
	if w.b.Len() == header {
		return // every check was one that cannot fail on a value that is set
	}
	s.cases = append(s.cases, w.b.String())
}

// enum writes the check that an enum's value is one of its values.
func (w *checkWriter) enum() {
	f := w.f
	vals := make([]string, len(f.Enums))
	plain := make([]string, len(f.Enums))
	for i, en := range f.Enums {
		vals[i] = strconv.Quote(en.Value)
		plain[i] = en.Value
	}
	msg := strconv.Quote("is not one of " + strings.Join(plain, ", "))
	if f.GoType == nil {
		// The enum type is generated, and has IsValid.
		w.line(1, "if !x.IsValid() {")
		w.line(2, "return errors.New(%s)", msg)
		w.line(1, "}")
		w.s.useStd("errors", w.at)
		return
	}
	// The Go type is the application's: one validator per type and values,
	// which every Check of a field of it calls.
	c := w.s.l.enumCheck(w.s, f, vals, msg, w.at)
	w.line(1, "if err := %s(x); err != nil {", c.Func)
	w.line(2, "return err")
	w.line(1, "}")
}

// enumCheckKey identifies the validator of the Go type ident with the
// quoted values vals.
func enumCheckKey(ident string, vals []string) string {
	return ident + "\x00" + strings.Join(vals, "\x00")
}

// enumCheck returns the validator of f's Go type with the quoted values
// vals, which fails with the quoted message msg, making it on the first
// field of the type and values. It is named veloxCheck and the type's name,
// with its package's name too when another type of that name has one.
func (l *lowerer) enumCheck(s *entState, f *Field, vals []string, msg string, at loc) *OutCheck {
	key := enumCheckKey(f.GoType.Ident, vals)
	if c, ok := l.enumChecks[key]; ok {
		c.users[s.name] = true
		return c.check
	}
	if l.enumChecks == nil {
		l.enumChecks = map[string]*enumCheck{}
	}
	qual, name, ok := strings.Cut(f.GoType.Ident, ".")
	if !ok {
		qual, name = "", qual
	}
	fn := "veloxCheck" + plugin.GoName(name)
	taken := func(n string) bool {
		return slices.ContainsFunc(l.checkList, func(c *enumCheck) bool { return c.check.Func == n })
	}
	if taken(fn) {
		fn = "veloxCheck" + plugin.GoName(qual) + plugin.GoName(name)
	}
	for i, base := 2, fn; taken(fn); i++ {
		fn = base + strconv.Itoa(i)
	}
	c := &enumCheck{
		check:  &OutCheck{Func: fn, Type: f.GoType.Ident, Values: vals, Msg: msg},
		schema: s.name, at: at, users: map[string]bool{s.name: true},
	}
	for _, p := range importNames(f.GoType) {
		c.paths = append(c.paths, p.path)
	}
	l.enumChecks[key] = c
	l.checkList = append(l.checkList, c)
	return c.check
}

// check writes the comparison of the check c, or reports why it cannot.
func (w *checkWriter) check(c loadjson.Check) {
	s, f, at := w.s, w.f, w.at
	args := make([]string, len(c.Args))
	for i, a := range c.Args {
		args[i] = strings.TrimSpace(string(a))
	}
	switch c.Kind {
	case "NotEmpty":
		w.notEmpty()
	case "MinLen", "MaxLen":
		w.byteLen(c.Kind, args)
	case "MinRuneLen", "MaxRuneLen":
		w.runeLen(c.Kind, args)
	case "Match":
		w.match(c, args)
	case "Range", "Min", "Max", "Positive", "Negative", "NonNegative":
		if !numeric[f.Type] {
			s.fail(at, "check %s is for number fields, not %s", c.Kind, f.Type)
			return
		}
		num := func(i int) (lit, text string, ok bool) { return w.num(c.Kind, args, i) }
		s.numberCheck(c.Kind, num, w.line, w.fail)
	default:
		s.fail(at, "unknown check %s", c.Kind)
	}
}

// num returns the argument i of the check kind as a literal of the element
// type, and as written; it reports a missing or ill-typed argument.
func (w *checkWriter) num(kind string, args []string, i int) (lit, text string, ok bool) {
	if i >= len(args) {
		w.s.fail(w.at, "check %s needs an argument", kind)
		return "", "", false
	}
	if !fits(w.f.Type, args[i]) {
		w.s.fail(w.at, "check %s: %s is not a %s", kind, args[i], w.f.Type)
		return "", "", false
	}
	if w.o.ElemType == w.f.Type {
		return args[i], args[i], true // an untyped constant is already of the type
	}
	return w.o.ElemType + "(" + args[i] + ")", args[i], true
}

// notEmpty writes the NotEmpty check.
func (w *checkWriter) notEmpty() {
	if w.o.Unset != "" {
		return // "" is unset and passes: the check could never fail
	}
	switch w.f.Type {
	case "string":
		w.line(1, `if x == "" {`)
	case "bytes":
		w.line(1, "if len(x) == 0 {")
	default:
		w.s.fail(w.at, "check NotEmpty is for string and bytes fields, not %s", w.f.Type)
		return
	}
	w.fail("must not be empty")
	w.line(1, "}")
}

// length returns the one argument of the length check kind, and whether it
// is one; it reports why it is not.
func (w *checkWriter) length(kind string, args []string) (int, bool) {
	if len(args) != 1 {
		w.s.fail(w.at, "check %s needs one argument", kind)
		return 0, false
	}
	n, err := strconv.Atoi(args[0])
	if err != nil {
		w.s.fail(w.at, "check %s: %s is not a length", kind, args[0])
		return 0, false
	}
	return n, true
}

// byteLen writes the MinLen or MaxLen check.
func (w *checkWriter) byteLen(kind string, args []string) {
	if w.f.Type != "string" && w.f.Type != "bytes" {
		w.s.fail(w.at, "check %s is for string and bytes fields, not %s", kind, w.f.Type)
		return
	}
	n, ok := w.length(kind, args)
	if !ok {
		return
	}
	if kind == "MinLen" && n <= 1 && w.o.Unset != "" {
		return // only "" is shorter, and "" is unset
	}
	if kind == "MinLen" {
		w.line(1, "if len(x) < %s {", args[0])
		w.fail("length is less than " + args[0])
	} else {
		w.line(1, "if len(x) > %s {", args[0])
		w.fail("length is more than " + args[0])
	}
	w.line(1, "}")
}

// runeLen writes the MinRuneLen or MaxRuneLen check.
func (w *checkWriter) runeLen(kind string, args []string) {
	if w.f.Type != "string" {
		w.s.fail(w.at, "check %s is for string fields, not %s", kind, w.f.Type)
		return
	}
	n, ok := w.length(kind, args)
	if !ok {
		return
	}
	if kind == "MinRuneLen" && n <= 1 && w.o.Unset != "" {
		return // only "" has fewer characters, and "" is unset
	}
	w.s.useStd("unicode/utf8", w.at)
	if kind == "MinRuneLen" {
		w.line(1, "if utf8.RuneCountInString(%s) < %s {", w.conv("string"), args[0])
		w.fail("length in characters is less than " + args[0])
	} else {
		w.line(1, "if utf8.RuneCountInString(%s) > %s {", w.conv("string"), args[0])
		w.fail("length in characters is more than " + args[0])
	}
	w.line(1, "}")
}

// match writes the Match check, whose regexp is compiled once in setup.
func (w *checkWriter) match(c loadjson.Check, args []string) {
	s := w.s
	var pat string
	if w.f.Type != "string" || len(args) != 1 || json.Unmarshal(c.Args[0], &pat) != nil {
		s.fail(w.at, "check Match is for string fields, with a pattern")
		return
	}
	s.useStd("regexp", w.at)
	s.setup = append(s.setup, fmt.Sprintf("re%d := regexp.MustCompile(%s)", s.regexps, strconv.Quote(pat)))
	w.line(1, "if !re%d.MatchString(%s) {", s.regexps, w.conv("string"))
	s.regexps++
	w.fail("does not match " + pat)
	w.line(1, "}")
}

// validators writes the call of each of the field's Validate functions.
func (w *checkWriter) validators(e *Entity) {
	f := w.f
	for j := range f.Validators {
		v := base(f)
		if v == "" {
			w.s.fail(w.at, "Validate is not allowed on a field of type %s", f.Type)
			break
		}
		var ref *loadjson.FuncRef
		if j < len(f.ValidatorRefs) {
			ref = &f.ValidatorRefs[j]
		}
		fn := w.s.schemaFunc(e, f, ref, fmt.Sprintf("Validators[%d]", j), fmt.Sprintf("func(%s) error", v), w.at)
		w.line(1, "if err := %s(%s); err != nil {", fn, w.conv(v))
		w.line(2, "return err")
		w.line(1, "}")
	}
}

// numberCheck writes the comparison of a number check.
func (s *entState) numberCheck(kind string, arg func(int) (string, string, bool), line func(int, string, ...any), fail func(string)) {
	cmpLine := func(op, lit, msg string) {
		line(1, "if x %s %s {", op, lit)
		fail(msg)
		line(1, "}")
	}
	switch kind {
	case "Range":
		lo, lt, ok1 := arg(0)
		hi, ht, ok2 := arg(1)
		if ok1 && ok2 {
			cmpLine("<", lo, "is less than "+lt)
			cmpLine(">", hi, "is more than "+ht)
		}
	case "Min":
		if lit, text, ok := arg(0); ok {
			cmpLine("<", lit, "is less than "+text)
		}
	case "Max":
		if lit, text, ok := arg(0); ok {
			cmpLine(">", lit, "is more than "+text)
		}
	case "Positive":
		cmpLine("<=", "0", "is not positive")
	case "Negative":
		cmpLine(">=", "0", "is not negative")
	case "NonNegative":
		cmpLine("<", "0", "is negative")
	}
}

// useStd records that the code uses the standard package p.
func (s *entState) useStd(p string, at loc) {
	s.use(p, p, at)
}
