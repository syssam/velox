package engine

import (
	"strconv"
	"strings"
)

// validDialect reports whether d is Postgres, MySQL or SQLite.
func validDialect(d Dialect) bool { return d == Postgres || d == MySQL || d == SQLite }

// quote writes ident quoted, with the quote character doubled inside it:
// in double quotes on PostgreSQL, in grave accents on MySQL and SQLite.
// SQLite reads a double-quoted name that names no column as a string
// literal, so a statement against a table without the column would compare
// with the name's text and read wrong rows, not fail; a name in grave
// accents is only ever a name.
func quote(d Dialect, b *strings.Builder, ident string) {
	q := byte('"')
	if d != Postgres {
		q = '`'
	}
	b.WriteByte(q)
	for i := range len(ident) {
		if ident[i] == q {
			b.WriteByte(q)
		}
		b.WriteByte(ident[i])
	}
	b.WriteByte(q)
}

// placeholder writes the n-th (from 1) parameter placeholder.
func placeholder(d Dialect, b *strings.Builder, n int) {
	if d == Postgres {
		b.WriteByte('$')
		b.WriteString(strconv.Itoa(n))
		return
	}
	b.WriteByte('?')
}

// noLimit is what goes after LIMIT when a query has an offset and no limit:
// MySQL and SQLite accept OFFSET only after LIMIT.
func noLimit(d Dialect) string {
	if d == MySQL {
		return "18446744073709551615"
	}
	return "-1"
}
