package engine

import (
	"context"
	"crypto/rand"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"
)

// The test factory: veloxtest.Create's work inside an insert. An insert
// whose context FactoryContext marked fills every column nothing gave a
// value, in two steps (ADR 0193):
//
//   - before the entity's hooks, each NOT NULL column without a default gets
//     a generated value, marked provisional: a hook's Fill replaces it as it
//     fills a zero column, so a scope's or a stamp's value wins, and a hook
//     that checks a value sees one;
//   - after the hooks, each required to-one relation's key still unset gets
//     a new row of its target, made the same way, so a hook can name the row
//     first.

// factoryKey is the context key of a factory insert: its value is a
// factory.
type factoryKey struct{}

// factory is the state of a factory's inserts: the chain of entities whose
// rows are being made, the outermost first, and the table of every entity
// of their package, in which a relation's target is found; nil when the
// entity has none, and then each entity's own table is read.
type factory struct {
	chain []*EntityInfo
	table *EntityTable
}

// FactoryContext returns ctx marked so that its inserts fill what nothing
// gave a value, as veloxtest.Create's do. t is the table of every entity
// of the package (FullTable), nil when it has none.
func FactoryContext(ctx context.Context, t *EntityTable) context.Context {
	if IsFactory(ctx) {
		return ctx
	}
	return context.WithValue(ctx, factoryKey{}, factory{table: t})
}

// factoryOf returns the state of ctx's factory, and false when ctx is no
// factory's.
func factoryOf(ctx context.Context) (factory, bool) {
	f, ok := ctx.Value(factoryKey{}).(factory)
	return f, ok
}

// IsFactory reports whether ctx is a factory's: an insert under it fills.
func IsFactory(ctx context.Context) bool {
	_, ok := factoryOf(ctx)
	return ok
}

// isProvisional reports whether column col of mu holds a value the factory
// filled that no hook's Fill has replaced; false outside a factory.
func isProvisional(mu *MutationState, col int) bool {
	return mu.provisional != nil && slices.Contains(*mu.provisional, col)
}

// unprovision marks column col of mu as filled by a hook: a later Fill
// keeps its value.
func unprovision(mu *MutationState, col int) {
	*mu.provisional = slices.DeleteFunc(*mu.provisional, func(c int) bool { return c == col })
}

// mutateSend is an insert's work inside its hooks.
type mutateSend = func(ctx context.Context, db *DB, mu *MutationState) error

// factorySeq numbers the values the factory generates, so that text and
// integer columns under a unique index do not collide within a process.
var factorySeq atomic.Int64

// factoryPrefill is the first step, before the hooks: it fills the columns
// of rows, entities of in, that nothing gave a value (not in given, a
// setter's, and still zero) and that are NOT NULL without a default and no
// relation's key, and records them in mu.provisional. t is the factory's
// table (factory.table).
func factoryPrefill(db *DB, in *EntityInfo, t *EntityTable, rows []unsafe.Pointer, given []int, mu *MutationState) error {
	var provisional []int
	mu.provisional = &provisional
	links, err := ownedLinks(in, t)
	if err != nil {
		return fmt.Errorf("velox: %s: factory: %w", in.Name, err)
	}
	gen := generatedKey(in)
	for col := range in.Columns {
		c := &in.Columns[col]
		if col == gen || slices.Contains(given, col) || c.Nullable || c.HasDefault || c.DefaultFunc != nil ||
			hasDBDefault(c, db.D) || c.Version || c.Codec {
			continue
		}
		if _, ok := linkAt(links, col); ok {
			continue
		}
		filled := false
		for _, r := range rows {
			ptr := fieldAddr(in, r, col)
			if !reflect.ValueOf(ptr).Elem().IsZero() {
				continue
			}
			v, err := factoryValue(in, col)
			if err != nil {
				return err
			}
			if v != nil {
				SetElem(ptr, v)
				filled = true
			}
		}
		if filled {
			provisional = append(provisional, col)
		}
	}
	return nil
}

// generatedKey is the column of in's key that the database assigns: its one
// integer primary-key column; -1 when it has none.
func generatedKey(in *EntityInfo) int {
	if len(in.PrimaryKey) != 1 {
		return -1
	}
	if z := reflect.Zero(GoType(in.Columns[in.PrimaryKey[0]])); z.CanInt() || z.CanUint() {
		return in.PrimaryKey[0]
	}
	return -1
}

// factorySend returns send preceded by the second step, after the hooks:
// each required to-one relation's key of rows that nothing gave a value
// (not in given(mu), a setter's or a hook's Set, and still zero, or nil)
// gets a new row of its target.
func factorySend(in *EntityInfo, rows []unsafe.Pointer, given func(mu *MutationState) []int, send mutateSend) mutateSend {
	return func(ctx context.Context, db *DB, mu *MutationState) error {
		f, _ := factoryOf(ctx)
		links, err := ownedLinks(in, f.table)
		if err != nil {
			return fmt.Errorf("velox: %s: factory: %w", in.Name, err)
		}
		g := given(mu)
		for _, l := range links {
			c := &in.Columns[l.OwnerCol]
			if slices.Contains(g, l.OwnerCol) || c.Nullable && c.RequiredEdge == "" {
				continue // given, or an optional relation, which stays unset
			}
			for _, r := range rows {
				ptr := fieldAddr(in, r, l.OwnerCol)
				if !reflect.ValueOf(ptr).Elem().IsZero() {
					continue
				}
				key, err := factoryParent(ctx, db, in, l)
				if err != nil {
					return err
				}
				SetElem(ptr, key)
			}
		}
		return send(ctx, db, mu)
	}
}

// ownedLinks returns in's to-one relations whose key column is in's own,
// a foreign key to the target's primary key, each target found in t, the
// table of every entity of in's package, or, when t is nil, in's own
// entity table, as a relation named in a condition is.
func ownedLinks(in *EntityInfo, all *EntityTable) ([]Link, error) {
	var out []Link
	for _, r := range in.rels {
		// A Via owns no key: a to-one Via of one edge reads its edge's.
		if r.Many || r.through != nil || r.via != nil {
			continue
		}
		var target *EntityInfo
		var ok bool
		var err error
		if all != nil {
			target, ok, err = all.target(targetName(rtype(r.typ)))
		} else {
			target, ok, err = lookupTarget(in, targetName(rtype(r.typ)))
		}
		if err != nil {
			return nil, fmt.Errorf("relation %s: %w", r.Name, err)
		}
		if !ok {
			return nil, fmt.Errorf("relation %s: its target %s is not in the entity table of %s", r.Name, targetName(rtype(r.typ)), in.Name)
		}
		l, err := r.Resolve(in, RelTarget{Get: func() (*EntityInfo, error) { return target, nil }, One: r.typ, Many: r.typ})
		if err != nil {
			return nil, err
		}
		if l.Join == nil && slices.Equal(l.Target.PrimaryKey, []int{l.TargetCol}) {
			out = append(out, l)
		}
	}
	return out, nil
}

// linkAt returns the link of links whose owner column is col.
func linkAt(links []Link, col int) (Link, bool) {
	for _, l := range links {
		if l.OwnerCol == col {
			return l, true
		}
	}
	return Link{}, false
}

// factoryParent inserts a new row of l's target under ctx, a factory's, so
// that the factory fills it too, and returns its key. A target already being
// made further out is a cycle of required relations, which no order of
// inserts satisfies.
func factoryParent(ctx context.Context, db *DB, in *EntityInfo, l Link) (any, error) {
	f, _ := factoryOf(ctx)
	f.chain = append(slices.Clip(f.chain), in)
	if slices.Contains(f.chain, l.Target) {
		return nil, fmt.Errorf("velox: %s: factory: relation %s needs a new %s, which needs one in turn: give %s a value", in.Name, l.Name, l.Target.Name, in.Columns[l.OwnerCol].Field)
	}
	t := infoTable(l.Target)
	row := t.New()
	if err := InsertTable(db, t, row).Exec(context.WithValue(ctx, factoryKey{}, f)); err != nil {
		return nil, fmt.Errorf("velox: %s: factory: a new %s for relation %s: %w", in.Name, l.Target.Name, l.Name, err)
	}
	return t.Value(row, l.TargetCol), nil
}

// enumValues is the method of a generated enum type.
type enumValues interface{ Values() []string }

// factoryValue returns a value for column col of in that passes its
// validators, or nil when the column's type is not one the factory makes
// and its zero value passes them. Text and integers take the next number of
// factorySeq, so a unique index holds; an enum takes its first value that
// passes.
func factoryValue(in *EntityInfo, col int) (any, error) {
	c := &in.Columns[col]
	t := GoType(*c)
	n := factorySeq.Add(1)
	var cands []reflect.Value
	if e, ok := reflect.TypeAssert[enumValues](reflect.Zero(t)); ok {
		for _, s := range e.Values() {
			cands = append(cands, reflect.ValueOf(s))
		}
	} else {
		cands = factoryCandidates(t, strings.ToLower(c.SchemaName), n)
	}
	if cands == nil {
		if err := factoryCheck(in, col, reflect.Zero(t).Interface()); err != nil {
			return nil, factoryNoValue(in, col)
		}
		return nil, nil
	}
	for _, v := range cands {
		if !v.CanConvert(t) {
			continue
		}
		x := v.Convert(t).Interface()
		if factoryCheck(in, col, x) == nil {
			return x, nil
		}
	}
	return nil, factoryNoValue(in, col)
}

// factoryCheck runs column col's validators on v; nil when in has none.
func factoryCheck(in *EntityInfo, col int, v any) error {
	if in.check == nil {
		return nil
	}
	return in.checkValue(col, v)
}

// factoryNoValue is the error of column col of in, which no generated
// value fits.
func factoryNoValue(in *EntityInfo, col int) error {
	c := &in.Columns[col]
	return fmt.Errorf("velox: %s: factory: no generated value of %s passes its validators: give it a setter", in.Name, c.Field)
}

// factoryCandidates returns the values tried, in order, for a column named
// name of type t, the n-th the factory fills; nil for a type it does not
// make.
func factoryCandidates(t reflect.Type, name string, n int64) []reflect.Value {
	s := strconv.FormatInt(n, 10)
	switch t.Kind() {
	case reflect.String:
		return reflectValues(name+"-"+s, letters(n), s, name+s+"@example.com", "https://example.com/"+name+"/"+s, strings.ToUpper(letters(n)))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		var out []reflect.Value
		for _, x := range []int64{n, n%100 + 1, 1, 0, -1} {
			if !reflect.Zero(t).OverflowInt(x) {
				out = append(out, reflect.ValueOf(x))
			}
		}
		return out
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		var out []reflect.Value
		for _, x := range []uint64{uint64(n), uint64(n%100 + 1), 1, 0} {
			if !reflect.Zero(t).OverflowUint(x) {
				out = append(out, reflect.ValueOf(x))
			}
		}
		return out
	case reflect.Float32, reflect.Float64:
		return reflectValues(float64(n), 1.0, 0.5, 0.0)
	case reflect.Bool:
		return reflectValues(false, true)
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			return reflectValues([]byte(name + "-" + s))
		}
	case reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			b := reflect.New(t).Elem()
			_, _ = rand.Read(b.Bytes())
			return []reflect.Value{b}
		}
	case reflect.Struct:
		if t == reflect.TypeFor[time.Time]() {
			now := time.Now().UTC().Truncate(time.Microsecond)
			return reflectValues(now, now.Add(-24*time.Hour), now.Add(24*time.Hour))
		}
	}
	return nil
}

// reflectValues returns xs as reflect.Values.
func reflectValues(xs ...any) []reflect.Value {
	out := make([]reflect.Value, len(xs))
	for i, x := range xs {
		out[i] = reflect.ValueOf(x)
	}
	return out
}

// letters writes n in base 26 with the letters a to z, so a column that
// takes only letters gets a distinct value too.
func letters(n int64) string {
	var b []byte
	for n > 0 {
		n--
		b = append(b, byte('a'+n%26))
		n /= 26
	}
	slices.Reverse(b)
	return string(b)
}
