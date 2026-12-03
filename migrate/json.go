package migrate

import (
	"encoding/json"
	"fmt"

	"github.com/syssam/velox"
)

// snapshotVersion is the version of the JSON this package reads and writes.
const snapshotVersion = 1

// snapshot is the JSON of a Schema.
type snapshot struct {
	Version int     `json:"version"`
	Dialect string  `json:"dialect"`
	Tables  []Table `json:"tables,omitempty"`
	Enums   []Enum  `json:"enums,omitempty"`
}

// MarshalJSON writes the schema as compact JSON, sorted, without Pos. It
// escapes <, > and & as encoding/json does, so that the bytes are the same
// whether the caller uses this method, json.Marshal or json.MarshalIndent. It
// refuses a Dialect that is not one of the three. It does not change s.
func (s Schema) MarshalJSON() ([]byte, error) {
	if !knownDialect(s.Dialect) {
		return nil, &Error{Code: "dialect", Reason: fmt.Sprintf("the schema has the unknown dialect %q", s.Dialect.String())}
	}
	c := s.clone()
	c.sort()
	return json.Marshal(snapshot{Version: snapshotVersion, Dialect: c.Dialect.String(), Tables: c.Tables, Enums: c.Enums})
}

// knownDialect reports whether d is a dialect a snapshot can hold.
func knownDialect(d velox.Dialect) bool {
	return d == velox.Postgres || d == velox.MySQL || d == velox.SQLite
}

// UnmarshalJSON reads what MarshalJSON writes. It refuses another version, a
// dialect it does not know, and a table, enum type, or a table's column,
// index or constraint listed twice.
func (s *Schema) UnmarshalJSON(data []byte) error {
	var in snapshot
	if err := json.Unmarshal(data, &in); err != nil {
		return &Error{Code: "json", Reason: "schema.json: " + err.Error(), cause: err}
	}
	if in.Version != snapshotVersion {
		return &Error{Code: "version", Reason: fmt.Sprintf("schema.json is version %d; this velox reads version %d", in.Version, snapshotVersion)}
	}
	var d velox.Dialect
	for _, c := range [...]velox.Dialect{velox.Postgres, velox.MySQL, velox.SQLite} {
		if c.String() == in.Dialect {
			d = c
		}
	}
	if d == 0 {
		return &Error{Code: "dialect", Reason: fmt.Sprintf("schema.json has the unknown dialect %q", in.Dialect)}
	}
	out := Schema{Dialect: d, Tables: in.Tables, Enums: in.Enums}
	if err := out.validate("schema.json"); err != nil {
		return err
	}
	*s = out
	s.sort()
	return nil
}
