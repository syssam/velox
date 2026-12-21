package veloxgql

import "github.com/syssam/velox"

// noNarrowingKey is the velox.WithValue key of a DB's WithoutNarrowing.
type noNarrowingKey struct{}

// WithoutNarrowing makes the connections and edges of generated code read
// every column of a row, rather than only those the GraphQL selection needs.
// Edges still batch: the first edge field resolved on a row of a page reads
// that edge for every row of it.
//
// It is for an application whose own code reads columns a client may not
// select, such as a field resolver, a directive, an audit hook, or an
// authorizer that judges the row: graphql-go's RedactRow and
// ObjectAuthorizer get the row as generated code read it. Narrowing gives
// that code the zero value of each column left out (decision 0189), so an
// owner check against a column left out sees 0.
// An explicit gqlgraph.Narrow still narrows.
//
//	db, err := velox.Connect("postgres", dsn, veloxgql.WithoutNarrowing())
//
// Every DB derived from it has it, as WithLimits says of limits.
func WithoutNarrowing() velox.Option { return velox.WithValue(noNarrowingKey{}, true) }

// Narrows reports whether generated code narrows reads on db to the
// selection: true unless WithoutNarrowing was given to db, and true for a nil
// db.
func Narrows(db *velox.DB) bool {
	if db == nil {
		return true
	}
	off, _ := velox.Value(db, noNarrowingKey{}).(bool)
	return !off
}
