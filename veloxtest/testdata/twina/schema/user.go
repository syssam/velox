// Package schema has a User whose package name and type name are those of
// twinb's, for TestCachedTellsPackagesApart.
package schema

import (
	"github.com/syssam/velox/schema"
	"github.com/syssam/velox/schema/field"
)

// User has the column alpha.
type User struct{ schema.Schema }

// Fields returns alpha.
func (User) Fields() []schema.Field { return []schema.Field{field.String("alpha")} }
