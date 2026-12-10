// Package schema has a User whose package name and type name are those of
// twina's, for TestCachedTellsPackagesApart.
package schema

import (
	"github.com/syssam/velox/schema"
	"github.com/syssam/velox/schema/field"
)

// User has the column beta.
type User struct{ schema.Schema }

// Fields returns beta.
func (User) Fields() []schema.Field { return []schema.Field{field.String("beta")} }
