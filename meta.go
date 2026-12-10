package velox

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/syssam/velox/internal/engine"
)

// Meta is an entity's metadata and scan plan. For generated code.
type Meta[E any] struct{ d metaState[E] }

// metaState is a Meta's state. Meta holds it as its only field, so that
// package untyped reaches it by a pointer conversion.
type metaState[E any] = engine.MetaState[E]

// stateOf is m's state, nil for a nil m.
func stateOf[E any](m *Meta[E]) *metaState[E] {
	if m == nil {
		return nil
	}
	return &m.d
}

// MetaOnce builds an entity's Meta on first use. For generated code. Its zero
// value is ready, so a generated file declares one without running anything at
// program start. A build that fails is kept, as one that succeeds is.
type MetaOnce[E any] struct {
	once sync.Once
	m    *Meta[E]
}

// Show is what an entity's String prints for p, a field that is a pointer:
// the value it points to, or nil. For generated code.
func Show[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

// Entity is the constraint velox's generic API puts on an entity type E: its
// pointer has the method velox-gen writes.
type Entity[E any] interface {
	*E
	VeloxMeta() *Meta[E]
}

// CheckEntity builds entity E's metadata and returns what is wrong with it:
// generated code that is out of date or hand-edited, a Policy or Hooks method
// the metadata does not bind, a panic in the metadata. A relation names its
// target where a Rel handle is used, so CheckEntity does not check
// relations: call CheckRelation for each (a test that calls only CheckEntity
// leaves the relations unchecked). velox-gen verify calls CheckEntity for
// every entity and CheckRelation for every relation.
func CheckEntity[E any, PE Entity[E]]() error {
	return PE(nil).VeloxMeta().d.Err
}

// Entities returns the metadata of every entity of E's generated package,
// sorted by Name: what ent's generated migrate.Tables lists. E is any one
// entity of the package. Each entity's table, its database schema, its
// columns and its primary key are there:
//
//	infos, err := velox.Entities[veloxgen.User]()
//	for _, in := range infos {
//		for _, k := range in.PrimaryKey {
//			fmt.Println(in.Table, in.Columns[k].Name)
//		}
//	}
//
// velox-gen writes the package's list of entities only when its schema
// declares behaviour (a Policy, Hooks or Interceptors, its own or a
// mixin's); for any other package, and for an entity written by hand,
// Entities returns an error. It returns E's error, or the errors of the
// entities whose metadata fails to build, and then no entities.
//
// Each call builds new values: a caller may change them, and velox's own
// metadata stays as it was.
func Entities[E any, PE Entity[E]]() ([]*EntityInfo, error) {
	m := PE(nil).VeloxMeta()
	return engine.PackageEntities(engine.FullTable(PE(nil)), m.d.Info, m.d.Err)
}

// HasRowFilter reports whether entity E's rows are filtered for reads: by an
// interceptor, or by a Read policy the schema declares or a scope adds. For
// generated code, such as a GraphQL filter that treats a key whose row is
// hidden as null. It is false when E's metadata failed to build; the
// entity's first statement reports why. It knows no DB, so a WithFilter
// filter does not count.
func (m *Meta[E]) HasRowFilter[_ Lazy[E]]() bool {
	if m == nil || m.d.Info == nil {
		return false
	}
	return engine.HasRowFilter(m.d.Info)
}

// kitOf builds entity E's kit from its scan plan.
func kitOf[E any](info *EntityInfo, addr func(*E, int) any) *engine.Kit {
	m := &metaState[E]{Info: info, Addr: addr, NilCols: engine.NilColumns(info)}
	typ := engine.ElemType((*E)(nil))
	return &engine.Kit{
		Value: func(p unsafe.Pointer, col int) any { return engine.Elem(addr((*E)(p), col)) },
		Scan: func(r engine.Rows, cols []int) (any, error) {
			n := len(info.Columns)
			if cols != nil {
				n = len(cols)
			}
			dst := make([]any, n)
			part := engine.NewBlocks(typ)
			for r.Next() {
				if err := scanRow(r, m, cols, dst, (*E)(part.Next())); err != nil {
					return nil, err
				}
			}
			return part, nil
		},
		Pick: func(all []any, ptrs []unsafe.Pointer, idx [][]int) []any {
			// An owner whose rows lie one after another in one of the scan's
			// arrays is that run of it; the others' rows are copied, all into
			// one array, so one allocation, not one per owner. Each owner's
			// slice is capped at its length, so an append to it copies first,
			// and keeps the whole array it is in alive, as the owners loaded
			// together usually live together: an owner in place keeps a scan
			// array of up to blockMax rows, the copied owners' among them.
			flags := make([]bool, len(idx)+len(ptrs))
			keep := flags[:len(idx)]
			buf := make([]E, engine.InPlace(all, idx, keep, flags[len(idx):]))
			out := make([]any, len(idx))
			at := 0
			for i, x := range idx {
				var part []E
				if keep[i] {
					part = unsafe.Slice((*E)(ptrs[x[0]]), len(x))
				} else {
					part = buf[at : at+len(x) : at+len(x)]
					for k, j := range x {
						part[k] = *(*E)(ptrs[j])
					}
					at += len(x)
				}
				out[i] = part
			}
			return out
		},
		Ptr:   func(p unsafe.Pointer) any { return (*E)(p) },
		Empty: func() any { return []E{} },
	}
}

// metaOf returns entity E's Meta, for generic code that cannot name E's
// pointer type in its constraints (a method of Rel[E, T]).
func metaOf[E any]() (*metaState[E], error) {
	p, ok := any((*E)(nil)).(interface{ VeloxMeta() *Meta[E] })
	if !ok {
		return nil, fmt.Errorf("velox: %v is not an entity: run go tool velox-gen", engine.ElemType((*E)(nil)))
	}
	m := &p.VeloxMeta().d
	return m, m.Err
}

// LinkEntities makes every entity of E's generated package a target that a
// condition by name on any of its entities finds, for names that
// application code, not the schema's behaviour, gives HasEdge, HasEdgeWith,
// FieldInSelect and FieldInSelectRaw when the statement runs. E is any one
// entity of the package. Call it once, before such statements run:
//
//	if err := velox.LinkEntities[veloxgen.Invoice](); err != nil {
//		log.Fatal(err)
//	}
//
// An entity's own table holds only the entities its behaviour names, so
// that a program links only the entities it uses (ADR 0199); LinkEntities
// links every entity of the package. It returns an error for a package
// without behaviour, which has no table of every entity, and for an entity
// written by hand.
func LinkEntities[E any, PE Entity[E]]() error {
	return engine.LinkTable(PE(nil))
}
