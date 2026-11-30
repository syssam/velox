package gqlgraph

import (
	"context"

	"github.com/syssam/velox"
	"github.com/syssam/velox/contrib/graphql/veloxgql/internal/gqlcore"
	"github.com/syssam/velox/untyped"
)

// selected returns the names of the fields selected on the objects of the
// GraphQL type typ that the field of ctx returns, as gqlcore.Selected says:
// ok is false where the caller must read every column.
func selected(ctx context.Context, typ string) (fields []string, ok bool) {
	return gqlcore.Selected(ctx, typ)
}

// narrow returns q reading only those of cols, column indexes, that q
// selects; nil cols leave q as it is.
//
// It never adds a column q leaves out (TableQuery.Selects). When q selects
// none of cols, q is left as it is too.
func narrow(q untyped.TableQuery, cols []int) untyped.TableQuery {
	if keep := selects(q, cols); len(keep) > 0 {
		return q.Columns(keep...)
	}
	return q
}

// selects is those of cols that q selects; nil for nil cols.
func selects(q untyped.TableQuery, cols []int) []int {
	if cols == nil {
		return nil
	}
	keep := make([]int, 0, len(cols))
	for _, c := range cols {
		if q.Selects(c) {
			keep = append(keep, c)
		}
	}
	return keep
}

// Narrow returns q reading only the columns that the selection of the field of
// ctx needs of t's type, as a connection or an edge narrows its own query: the
// key and the foreign keys the type always reads, then the column of each
// selected field. It is for a query the application writes itself, where
// velox cannot see what its resolvers need, in a field that returns the type
// or a connection to it, as the generated Paginate reads.
//
// q is left as it is, reading every column, where the selection holds a field
// that is none of the type's columns or edges, an application's own, or
// cannot be read, and outside a GraphQL field. Narrow never adds a column q
// leaves out. A resolver or a directive handed a row sees the zero value of
// each column the selection leaves out: one that reads a column the client
// did not select must not be narrowed.
func Narrow[E any](ctx context.Context, q velox.Query[E], t *Type) velox.Query[E] {
	fields, ok := selected(ctx, t.Name)
	return narrowTo(q, t, fields, ok)
}

// NarrowIn is Narrow for a field that returns an interface or a union the type
// belongs to, such as a federation subgraph's _entities: the fields its
// fragments on the type select.
func NarrowIn[E any](ctx context.Context, q velox.Query[E], t *Type) velox.Query[E] {
	fields, ok := gqlcore.SelectedIn(ctx, t.Name)
	return narrowTo(q, t, fields, ok)
}

// narrowTo is q narrowed to the columns of t's fields, when ok.
func narrowTo[E any](q velox.Query[E], t *Type, fields []string, ok bool) velox.Query[E] {
	if !ok {
		return q
	}
	cols := t.columns(fields, nil)
	if keep := selects(untyped.FromQuery(q), cols); len(keep) > 0 {
		return untyped.QueryColumns(q, keep...)
	}
	return q
}
