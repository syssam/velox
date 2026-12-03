package engine

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"unsafe"
)

// Kit is the code velox needs to handle an entity whose type it does not
// know at the point of use: loading a relation to it. MetaOnce.Load builds
// it, so it is compiled once, in the entity's own package.
type Kit struct {
	Value func(p unsafe.Pointer, col int) any                       // the value of column col of the entity at p
	Scan  func(r Rows, cols []int) (any, error)                     // every row, into a new *blocks; cols as in Statement.Columns
	Pick  func(all []any, ptrs []unsafe.Pointer, idx [][]int) []any // for each idx, a []E of the rows at ptrs[idx...], which JoinBlocks gave of all; see InPlace
	Ptr   func(p unsafe.Pointer) any                                // p as *E
	Empty func() any                                                // []E{}
}

// Holder has the layout of One[T] and Many[T], so that velox's non-generic
// loader can fill a relation field through its offset (TestHolderLayout).
type Holder struct {
	V      any
	Loaded bool
}

// EdgeDescriptor is one relation field of a generated Desc: its name and the columns
// that key it. For generated code. EdgeTo, EdgeBidi and EdgeThrough make it. It carries
// no target entity: the use site supplies that (see EdgeTo).
type EdgeDescriptor struct {
	name string

	explicit  bool     // EdgeTo or EdgeThrough made it; a literal EdgeDescriptor is refused
	ownerCol  int      // an index into the owner's Columns
	targetCol int      // an index into the target's Columns
	through   *Through // EdgeThrough's join entity; nil for any other relation
	bidi      any      // EdgeBidi made it: the reflect.Type of T, which must be the owner; nil otherwise
	via       *viaEdge // SetEdgeVia made it an edge.Via; nil otherwise
	// holders are the reflect.Types of One[T] and Many[T] for the target T:
	// the types the relation's field may have.
	holders [2]any
}

// viaEdge marks a relation as an edge.Via: read-only, and, through a join
// entity, read under that entity's Read conditions.
type viaEdge struct {
	filtered  bool // the schema's Via has Where conditions
	recursive bool // the schema's Via is Recursive: its edge is followed at any depth
}

// relation is a relation field of an entity, resolved on first use.
// Resolving reads the target's EntityInfo, never the target's relations, so
// relations that point at each other, or at their own entity, cannot wait on
// each other.
type relation struct {
	Name string
	Many bool
	Off  uintptr // the field's offset in the owner
	typ  any     // the reflect.Type of One[T] or Many[T]

	// The key, as EdgeTo and EdgeThrough wrote it.
	ownerCol  int
	targetCol int
	through   *Through // EdgeThrough's join entity; nil for any other relation
	via       *viaEdge // an edge.Via; nil otherwise
	// where are an edge.Via's Where conditions, by name, as bind found
	// them on the schema (SetViaWhere); nil until then.
	where []Predicate
	once  sync.Once
	link  Link
	err   error
}

// Link is a resolved relation: owner.Columns[ownerCol] equals
// target.Columns[targetCol] or, for a many-to-many relation, the owner's and
// the target's columns each equal a column of a row of the join entity.
type Link struct {
	Name       string // the relation's field in the owner
	Many       bool   // a Many field: the relation can hold several rows, and cannot be joined
	Target     *EntityInfo
	OwnerCol   int
	TargetCol  int
	Join       *EntityInfo // many-to-many: the join entity; nil otherwise
	JoinOwner  int         // join's column equal to owner.Columns[ownerCol]
	JoinTarget int         // join's column equal to target.Columns[targetCol]
	// JoinUnfilled are the join's columns an insert would write as a zero
	// that the schema calls required (Through.Unfilled).
	JoinUnfilled []int
	// TextKey compares the owner's integer column with the target's text
	// column as text, casting the owner's side: a FieldInSelect whose key
	// column holds ids as text (ADR 0091).
	TextKey bool
	// TextTarget compares the owner's text column with the target's integer
	// column as text, casting the target's side: a FieldInSelect whose
	// column holds ids as text (ADR 0157).
	TextTarget bool
	// Raw is the reason of a FieldInSelectRaw: when it is set, the scope
	// adds none of the target's Read conditions inside the EXISTS (ADR
	// 0157), and Statement.RawReasons reports it.
	Raw string
	// Via says the relation is an edge.Via: it is read-only, and a Via
	// through a join entity reads that entity's rows under its Read
	// conditions (JoinOn), which a many-to-many relation's join entity
	// cannot have.
	Via bool
	// Where are an edge.Via's conditions on the target, resolved against
	// it. Every read of the relation adds them to the target's.
	Where []Node
	// JoinOn are the join entity's Read conditions, its interceptors',
	// filters' and policy's, that the scope adds inside an EXISTS on a Via
	// through it; nil for any other relation.
	JoinOn []Node
	// Recursive says the relation is a recursive edge.Via: a walk of one
	// edge of an entity to itself, at any depth. Join is then the target
	// itself, each of whose rows is a step: a row is reached from a row r
	// when its column JoinOwner equals r's column Next, and the first step
	// from the owner's OwnerCol. JoinTarget and TargetCol are the target's
	// primary key, which the walk yields. JoinOn, the target's Read
	// conditions, apply to every step, so a row the reader cannot see
	// hides the rows reached through it.
	Recursive bool
	Next      int
}

// RelTarget is a relation's target as the use site names it: the getter of
// the target's metadata, and the reflect.Types of One[T] and Many[T], which
// the owner's field must be one of. The types are type descriptors only
// (One and Many hold their value as any), so naming them does not link T's
// metadata or its code. The zero value names no target.
type RelTarget struct {
	Get       func() (*EntityInfo, error)
	One, Many any
}

// Resolve returns the relation's link. A relation has no target of its own,
// so that the owner's metadata does not keep the target's code in every
// program that links the owner: the use site, which names the target's type,
// passes use. Every resolution checks that use names the entity the field
// holds, before the cached link is consulted: the link is built from the
// owner's and the target's columns, never from the handle, so a handle that
// fails the check neither gets the good handle's link nor spoils it. The check
// is two comparisons and allocates nothing.
func (r *relation) Resolve(owner *EntityInfo, use RelTarget) (Link, error) {
	if use.Get == nil {
		return Link{}, r.fail(owner, "it has no target in the generated code; run go tool velox-gen")
	}
	// The handle's T must be the entity the field holds, or loading would
	// fill the field with rows of another type and Get would find none.
	if ft := rtype(r.typ); ft != rtype(use.One) && ft != rtype(use.Many) {
		return Link{}, r.fail(owner, "the field is a %v, but the Rel handle names %s; run go tool velox-gen", ft, targetName(rtype(use.One)))
	}
	r.once.Do(func() { r.link, r.err = r.build(owner, use) })
	return r.link, r.err
}

// fail is a *SchemaError about r, an error of owner's relation.
func (r *relation) fail(owner *EntityInfo, format string, args ...any) error {
	return &SchemaError{Entity: owner.Name, Field: r.Name, Reason: fmt.Sprintf(format, args...)}
}

// build resolves the relation against use, whose handle resolve has checked.
func (r *relation) build(owner *EntityInfo, use RelTarget) (Link, error) {
	fail := func(format string, args ...any) (Link, error) {
		return Link{}, r.fail(owner, format, args...)
	}
	t, err := use.Get()
	if err != nil {
		return fail("its target %s is invalid: %s", targetName(rtype(r.typ)), strings.TrimPrefix(err.Error(), "velox: "))
	}
	l := Link{Target: t, Name: r.Name, Many: r.Many}
	// The indexes are literals in generated code: an index out of range
	// is stale or hand-edited code, and would panic on first use.
	if r.ownerCol < 0 || r.ownerCol >= len(owner.Columns) {
		return fail("its key names column %d of %s, which has %d", r.ownerCol, owner.Name, len(owner.Columns))
	}
	if r.targetCol < 0 || r.targetCol >= len(t.Columns) {
		return fail("its key names column %d of %s, which has %d", r.targetCol, t.Name, len(t.Columns))
	}
	l.OwnerCol, l.TargetCol = r.ownerCol, r.targetCol
	if r.via != nil {
		var err error
		if l, err = r.buildVia(owner, l); err != nil {
			return fail("%v", err)
		}
	}
	if r.through != nil {
		return r.buildThrough(owner, l, fail)
	}
	if err := sameKey(owner, l.OwnerCol, t, l.TargetCol); err != nil {
		return fail("%v", err)
	}
	if r.via != nil && r.via.recursive {
		var err error
		if l, err = r.buildRecursive(owner, l); err != nil {
			return fail("%v", err)
		}
	}
	return l, nil
}

// The columns of a recursive Via's walk, a WITH RECURSIVE table: the
// owner's key a row was reached from, the row's primary key, and the
// value the next step matches. A step's conditions name the target's
// columns unqualified, so the target may have no column of these names.
const (
	walkRoot = "vx_root"
	walkNode = "vx_node"
	walkNext = "vx_next"
)

// buildRecursive makes l, the link of a recursive edge.Via, the walk of
// its edge (Link.Recursive). The edge goes from owner to owner, the
// relation is a Many field, and the owner's primary key is one column,
// which identifies the rows the walk reaches.
func (r *relation) buildRecursive(owner *EntityInfo, l Link) (Link, error) {
	switch {
	case l.Target != owner:
		return l, fmt.Errorf("a recursive Via follows an edge of %s to itself, not to %s; run go tool velox-gen", owner.Name, l.Target.Name)
	case !r.Many:
		return l, fmt.Errorf("a recursive Via needs a Many field; run go tool velox-gen")
	case len(owner.PrimaryKey) != 1:
		return l, fmt.Errorf("a recursive Via needs a primary key of one column, and %s's has %d", owner.Name, len(owner.PrimaryKey))
	}
	for _, c := range owner.Columns {
		if c.Name == walkRoot || c.Name == walkNode || c.Name == walkNext {
			return l, fmt.Errorf("the column %q has the name of a column velox gives a recursive Via's walk", c.Name)
		}
	}
	pk := owner.PrimaryKey[0]
	l.Join, l.JoinOwner, l.JoinTarget = l.Target, l.TargetCol, pk
	l.Next, l.TargetCol, l.Recursive = l.OwnerCol, pk, true
	return l, nil
}

// buildVia marks l, the link of an edge.Via, as one, with the Via's Where
// conditions resolved against its target. A filtered Via whose conditions
// bind did not find on the schema is refused, so that the relation never
// reads rows its Where leaves out.
func (r *relation) buildVia(owner *EntityInfo, l Link) (Link, error) {
	l.Via = true
	if !r.via.filtered {
		return l, nil
	}
	if len(r.where) == 0 {
		return l, fmt.Errorf("its Where conditions were not found on %s's schema value, the Descriptor's Schema; run go tool velox-gen", owner.Name)
	}
	for i, p := range r.where {
		if err := viaNamesNoVia(l.Target, p.n); err != nil {
			return l, fmt.Errorf("condition %d of its Where: %w", i, err)
		}
		n, err := resolveNamed(l.Target, p.n)
		if err == nil {
			err = PredErr(n)
		}
		if err != nil {
			return l, fmt.Errorf("condition %d of its Where, on %s: %w", i, l.Target.Name, err)
		}
		l.Where = append(l.Where, n)
	}
	return l, nil
}

// viaNamesNoVia refuses a Via's condition n on entity in that names an
// edge.Via by HasEdge or HasEdgeWith, at any depth: a Via's conditions name
// declared edges only, so that resolving them never waits on a Via's own.
func viaNamesNoVia(in *EntityInfo, n Node) error {
	if n.Op != opNamedEdge {
		for _, k := range n.Kids {
			if err := viaNamesNoVia(in, k); err != nil {
				return err
			}
		}
		return nil
	}
	name := nodeName(n)
	i := slices.IndexFunc(in.rels, func(r *relation) bool { return r.Name == name })
	if i < 0 {
		return nil // resolving it reports the name
	}
	if in.rels[i].via != nil {
		return fmt.Errorf("it names the Via edge %s.%s; a Via's conditions name declared edges only", in.Name, name)
	}
	// Without a table or a target, resolving the condition reports why.
	target, ok := viaTarget(in, in.rels[i])
	if !ok {
		return nil
	}
	for _, k := range n.Kids {
		if err := viaNamesNoVia(target, k); err != nil {
			return err
		}
	}
	return nil
}

// buildThrough resolves a many-to-many relation, l with its owner's and
// target's columns checked, by adding the join entity and its columns. A
// Via through a join entity (l.Via) may be to-one, and its join entity
// may have Read conditions, which apply to every read through it.
func (r *relation) buildThrough(owner *EntityInfo, l Link, fail func(string, ...any) (Link, error)) (Link, error) {
	if !r.Many && !l.Via {
		return fail("a many-to-many relation needs a Many field")
	}
	j, err := r.through.Join()
	if err != nil {
		return fail("its join entity is invalid: %s", strings.TrimPrefix(err.Error(), "velox: "))
	}
	// Has reads the join rows inside its EXISTS, bound to the owner and the target,
	// which are scoped, while a query of their own would need a condition: the two
	// could disagree. So a join entity, or an edge schema, cannot have a Read
	// policy or an interceptor. Its Insert and Write policies apply only to
	// writes of its rows, which they may check. A Via reads the middle
	// entity's rows under their Read conditions in every read instead.
	kind, aKind := linksKind(j)
	if j.policy.reads() && !l.Via {
		return fail("its %s %s has a Read policy; %s is read through its two sides, whose Read policies apply, and cannot have one of its own", kind, j.Name, aKind)
	}
	if len(j.filters) > 0 && !l.Via {
		return fail("its %s %s has interceptors; %s is read through its two sides, whose interceptors apply, and cannot have its own", kind, j.Name, aKind)
	}
	for _, c := range [...]int{r.through.OwnerCol, r.through.TargetCol} {
		if c < 0 || c >= len(j.Columns) {
			return fail("its key names column %d of %s, which has %d", c, j.Name, len(j.Columns))
		}
	}
	for _, c := range r.through.Unfilled {
		if c < 0 || c >= len(j.Columns) {
			return fail("it names unfilled column %d of %s, which has %d", c, j.Name, len(j.Columns))
		}
	}
	l.Join, l.JoinOwner, l.JoinTarget, l.JoinUnfilled = j, r.through.OwnerCol, r.through.TargetCol, r.through.Unfilled
	if err := sameKey(owner, l.OwnerCol, j, l.JoinOwner); err != nil {
		return fail("%v", err)
	}
	if err := sameKey(j, l.JoinTarget, l.Target, l.TargetCol); err != nil {
		return fail("%v", err)
	}
	return l, nil
}

// linksKind names the entity j that holds a many-to-many relation's links,
// bare and with its article: an edge schema, keyed by an ID of its own, or
// a join entity, keyed by its two columns.
func linksKind(j *EntityInfo) (kind, aKind string) {
	if len(j.PrimaryKey) == 1 {
		return "edge schema", "an edge schema"
	}
	return "join entity", "a join entity"
}

// sameKey reports whether a.Columns[ac] and b.Columns[bc] can key a
// relation: neither is encoded, and their types, without a pointer, are one
// comparable type.
func sameKey(a *EntityInfo, ac int, b *EntityInfo, bc int) error {
	x, y := a.Columns[ac], b.Columns[bc]
	for _, k := range [...]struct {
		e *EntityInfo
		c ColumnInfo
	}{{a, x}, {b, y}} {
		if k.c.Codec {
			return fmt.Errorf("the key %s.%s is an encoded column, which cannot be compared", k.e.Name, k.c.Field)
		}
	}
	if base(x.Type) != base(y.Type) {
		return fmt.Errorf("the key types differ: %s.%s is %v and %s.%s is %v", a.Name, x.Field, base(x.Type), b.Name, y.Field, base(y.Type))
	}
	if !base(x.Type).Comparable() {
		return fmt.Errorf("a key of type %v cannot be compared", base(x.Type))
	}
	return nil
}

// base is the reflect.Type v holds without one level of pointer: *int64 and
// int64 are the same key.
func base(v any) reflect.Type {
	t := rtype(v)
	if t.Kind() == reflect.Pointer {
		return t.Elem()
	}
	return t
}

// targetName is the name of T in the relation field type One[T] or Many[T].
func targetName(t reflect.Type) string {
	n := t.Name()
	if i := strings.IndexByte(n, '['); i >= 0 && strings.HasSuffix(n, "]") {
		return n[i+1 : len(n)-1]
	}
	return n
}

// RelRef names relation i of an entity without reading the entity's
// metadata: the owner function reads it, and runs only when the statement
// that holds the condition does (resolve). Building a condition inside an
// entity's Policy or Hooks, which Load calls while it builds that entity's
// metadata, then does not wait on itself.
type RelRef struct {
	Owner  func() (*EntityInfo, error)
	Target RelTarget // the relation's target, named by the use site
	I      int32
}

// Link resolves the relation.
func (r RelRef) Link() (Link, error) {
	in, err := r.Owner()
	if err != nil {
		return Link{}, err
	}
	if r.I < 0 || int(r.I) >= len(in.rels) {
		return Link{}, fmt.Errorf("velox: %s: has no relation %d; run go tool velox-gen", in.Name, r.I)
	}
	return in.rels[r.I].Resolve(in, r.Target)
}

// ColRef is the correlation of a subquery made by a column handle's Select
// and InSelect: the owner's column OwnerCol equals the target's column
// TargetCol. Like RelRef it reads no metadata until the statement that holds
// it runs. Its EXISTS node has Col -1, so render's cache keys tell it from a
// relation's.
type ColRef struct {
	Owner, Target       func() (*EntityInfo, error)
	OwnerCol, TargetCol int32
}

// Link resolves the correlation to a link with no join.
func (r ColRef) Link() (Link, error) {
	owner, err := r.Owner()
	if err != nil {
		return Link{}, err
	}
	target, err := r.Target()
	if err != nil {
		return Link{}, err
	}
	if r.OwnerCol < 0 || int(r.OwnerCol) >= len(owner.Columns) {
		return Link{}, fmt.Errorf("velox: %s: has no column %d; run go tool velox-gen", owner.Name, r.OwnerCol)
	}
	if r.TargetCol < 0 || int(r.TargetCol) >= len(target.Columns) {
		return Link{}, fmt.Errorf("velox: %s: has no column %d; run go tool velox-gen", target.Name, r.TargetCol)
	}
	return Link{Target: target, OwnerCol: int(r.OwnerCol), TargetCol: int(r.TargetCol)}, nil
}

// owner is the entity whose column the correlation names.
func (r ColRef) owner() (*EntityInfo, error) { return r.Owner() }

// owner is the entity whose relation r names.
func (r RelRef) owner() (*EntityInfo, error) { return r.Owner() }

// linkRef is an EXISTS's correlation not yet resolved: a RelRef or a ColRef.
type linkRef interface {
	Link() (Link, error)
	owner() (*EntityInfo, error)
}

// OfNode is Rel.Of's condition for the relation ref names, with its Where
// conditions where and their error err, for the owners at ps.
func OfNode(ref RelRef, where []Predicate, err error, ps []unsafe.Pointer) Node {
	if err != nil {
		return Node{Op: OpInvalid, V: err}
	}
	l, err := ref.Link()
	if err != nil {
		return Node{Op: OpInvalid, V: err}
	}
	owner, _ := ref.Owner() // link read it without an error
	keys := make([]any, 0, len(ps))
	for _, p := range ps {
		if p == nil {
			return Node{Op: OpInvalid, V: fmt.Errorf("velox: %s: Of was given a nil owner", owner.Name)}
		}
		if k, ok := keyOf(owner.kit.Value(p, l.OwnerCol)); ok {
			keys = append(keys, k)
		}
	}
	n := Node{Op: OpIn, Col: int32(l.TargetCol), V: keys, W: l.Target}
	switch {
	case l.Recursive:
		// The rows the walk from the owners' keys reaches, as the target's
		// key IN the walk. The scope adds the target's Read conditions to
		// the first step, the kids, and to every later one, JoinOn.
		w := Link{Target: l.Target, Join: l.Join, Via: true, Recursive: true, OwnerCol: l.TargetCol, TargetCol: l.TargetCol,
			JoinOwner: l.JoinOwner, JoinTarget: l.JoinTarget, Next: l.Next}
		n = Node{Op: OpExists, Col: -1, V: w, Kids: []Node{{Op: OpIn, Col: int32(l.JoinOwner), V: keys, W: l.Join}}}
	case l.Join != nil && l.Via:
		// An EXISTS on the middle entity of a Via, correlated with the
		// target's column: the scope adds the middle entity's Read
		// conditions inside it, as it adds them to any EXISTS's target.
		n = Node{Op: OpExists, Col: -1, V: Link{Target: l.Join, OwnerCol: l.TargetCol, TargetCol: l.JoinTarget},
			Kids: []Node{{Op: OpIn, Col: int32(l.JoinOwner), V: keys, W: l.Join}}}
	case l.Join != nil:
		// The target's own scope applies to the statement that holds the
		// condition.
		n = Node{Op: OpThrough, Col: int32(l.TargetCol), V: l.Join, W: l.JoinTarget,
			Kids: []Node{{Op: OpIn, Col: int32(l.JoinOwner), V: keys, W: l.Join}}}
	}
	if len(where) == 0 && len(l.Where) == 0 {
		return n
	}
	kids := make([]Node, 0, 1+len(where)+len(l.Where))
	kids = append(kids, n)
	for _, p := range where {
		kids = append(kids, p.n)
	}
	kids = append(kids, l.Where...) // a Via's own conditions on the target
	return Group(OpAnd, kids)
}

// RelOffset is the offset of relation i's field in the owner's struct, where a
// joined row is stored, or why the relation is not a field of the entity.
func RelOffset(in *EntityInfo, i int32) (uintptr, error) {
	if i < 0 || int(i) >= len(in.rels) {
		return 0, fmt.Errorf("velox: %s: has no relation %d; run go tool velox-gen", in.Name, i)
	}
	return in.rels[i].Off, nil
}

// SetViaWhere keeps ps, the Where conditions of the edge.Via named name on
// in's schema, on its relation, whose link resolves them against its
// target. bind calls it while it builds in's metadata. A name that is not
// a Via the generated code says has Where is the entity's *SchemaError.
func SetViaWhere(in *EntityInfo, name string, ps []Predicate) error {
	i := slices.IndexFunc(in.rels, func(r *relation) bool { return r.Name == name })
	switch {
	case i < 0:
		return &SchemaError{Entity: in.Name, Field: name, Reason: "the schema declares the Via edge, which the generated code does not have; run go tool velox-gen"}
	case in.rels[i].via == nil || !in.rels[i].via.filtered:
		return &SchemaError{Entity: in.Name, Field: name, Reason: "the schema's Via has Where conditions the generated code does not know of; run go tool velox-gen"}
	}
	in.rels[i].where = ps
	return nil
}

// viaTarget is the target of in's relation r, found through in's entity
// table; false when in has no table or the table no such target.
func viaTarget(in *EntityInfo, r *relation) (*EntityInfo, bool) {
	t, err := in.entityTable()
	if err != nil {
		return nil, false
	}
	target, ok, err := t.target(targetName(r.typ.(reflect.Type)))
	return target, ok && err == nil
}
