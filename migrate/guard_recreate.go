package migrate

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/ddl"
)

// checkRecreates refuses f's statements from index from on when one replaces
// what the database holds of a column or constraint and does not write what the
// model cannot hold of it: a MySQL MODIFY, CHANGE or CONVERT TO, a PostgreSQL
// ALTER COLUMN TYPE, and a constraint dropped and added again here or in a later
// pending file, as a retype of its column does. It runs before the file does: no
// statement is undone on MySQL, and what is refused has not begun on PostgreSQL.
// Each statement's names are followed back to what the database holds now. A
// statement it cannot read on a table with such an attribute is refused as well.
func (s *session) checkRecreates(ctx context.Context, f File, from int) error {
	w := &recreates{s: s, ctx: ctx, f: f, file: f, cur: s.home(), tables: map[string]*tableState{}}
	for _, q := range f.Statements[from:] {
		if err := w.statement(&fileLinter{d: s.d, src: q, ws: lex(s.d, q)}); err != nil {
			return err
		}
	}
	w.quiet = true
	for _, later := range s.later {
		if !w.anyDropped() {
			break
		}
		w.file = later
		for _, q := range later.Statements {
			if err := w.statement(&fileLinter{d: s.d, src: q, ws: lex(s.d, q)}); err != nil {
				return err
			}
		}
	}
	if w.fail != nil {
		return w.fail
	}
	if len(w.lines) == 0 {
		return nil
	}
	return lossError(f, w.object, "a statement of it would lose what the schema model cannot hold", w.lines, w.targets,
		"to keep one, write it into the statement in the file")
}

// home is the default database or schema Up runs in.
func (s *session) home() string {
	if s.d == velox.MySQL {
		return s.db
	}
	return s.schema
}

// A recreates walks a file's statements, keeping what each name is now.
type recreates struct {
	s              *session
	ctx            context.Context
	f, file        File // f is checked; file is the one read now, f or a later one
	cur            string
	tables         map[string]*tableState
	quiet          bool // past f: only a constraint added again counts
	read           bool // every table's notes were lost: once is enough
	lines, targets []string
	object         string
	fail           error // reading what a name resolves to
	indexes        []droppedIndex
	uses           map[string][]mysqlUse // MySQL: by database
	remakes        map[string]bool       // MySQL: the views and triggers the file makes or drops
	where          map[string]string     // PostgreSQL: the schema of an unqualified table
	built          []builtIndex          // PostgreSQL: the indexes the walk made, for a rename of one
}

// A tableState is a table of the walk: where it is in the database, its notes
// with keeps, and its columns' names in the database by their names now, ""
// for a column the file made.
type tableState struct {
	ref     TableRef
	made    bool // the file made it, so it holds nothing yet
	read    bool
	def     Table
	notes   []note
	cols    map[string]string
	dropped []droppedKey
	shapes  map[string]indexShape // MySQL: its indexes, as mysqlShapes reads them
	enums   map[string]bool       // the enum types it uses, as enumCasts
}

// A droppedKey is a constraint with a keep the file dropped.
type droppedKey struct {
	name string
	cols []string // of a foreign key
	note note
}

func (w *recreates) anyDropped() bool {
	if len(w.indexes) > 0 {
		return true
	}
	for _, st := range w.tables {
		if len(st.dropped) > 0 {
			return true
		}
	}
	return false
}

// key is a column's or constraint's name as it compares.
func (w *recreates) key(name string) string {
	if w.s.d == velox.MySQL {
		return strings.ToLower(name)
	}
	return name
}

// word is the i-th word as a name: PostgreSQL folds it unless quoted.
func (w *recreates) word(l *fileLinter, i int) string {
	if w.s.d == velox.Postgres && !l.ws[i].quoted {
		return strings.ToLower(l.ws[i].text)
	}
	return l.ws[i].text
}

// tableAt reads a table's name at i, against the walk's default database.
func (w *recreates) tableAt(l *fileLinter, i int) (TableRef, int, bool) {
	raw, j, ok := l.tableRef(i)
	if !ok || l.punct(j, ".") {
		return TableRef{}, i, false
	}
	ref := TableRef{Name: w.word(l, j-1)}
	if raw.Schema != "" {
		ref.Schema = w.word(l, i)
	} else {
		ref.Schema = w.resolve(ref.Name)
	}
	return w.norm(ref), j, true
}

// resolve is the schema of the table an unqualified name reads on PostgreSQL, by
// the search path as the server walks it, unless the walk knows the name in Up's
// schema already; "" for Up's.
func (w *recreates) resolve(name string) string {
	if w.s.d != velox.Postgres {
		return ""
	}
	if _, ok := w.tables[name]; ok {
		return ""
	}
	if nsp, ok := w.where[name]; ok {
		return nsp
	}
	var nsp string
	err := eachRow(w.ctx, w.s.conn, `SELECT n.nspname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE c.oid = to_regclass($1)`,
		[]any{ddl.Ident(velox.Postgres, name)}, func(rows *sql.Rows) error { return rows.Scan(&nsp) })
	if err != nil {
		w.fail = cmp.Or(w.fail, fmt.Errorf("migrate: %s: resolving %s: %w", w.f.Path, name, err))
	}
	if w.where == nil {
		w.where = map[string]string{}
	}
	w.where[name] = nsp
	return nsp
}

// norm is ref with its database written only when it is not Up's.
func (w *recreates) norm(ref TableRef) TableRef {
	ref.Schema = cmp.Or(ref.Schema, w.cur)
	if ref.Schema == w.s.home() || w.s.d == velox.MySQL && strings.EqualFold(ref.Schema, w.s.home()) {
		ref.Schema = ""
	}
	return ref
}

// columnAt reads a column's name at i, the last part of a qualified one.
func (w *recreates) columnAt(l *fileLinter, i int) (string, int, bool) {
	for i < len(l.ws) && l.isName(i) {
		if !l.punct(i+1, ".") {
			return w.word(l, i), i + 1, true
		}
		i += 2
	}
	return "", i, false
}

// state is the walk's table named ref.
func (w *recreates) state(ref TableRef) *tableState {
	k := strings.ToLower(ref.String())
	if w.s.d != velox.MySQL {
		k = ref.String()
	}
	st := w.tables[k]
	if st == nil {
		st = &tableState{ref: ref, cols: map[string]string{}}
		w.tables[k] = st
	}
	return st
}

// put makes name the table st, or a new one when st is nil.
func (w *recreates) put(ref TableRef, st *tableState) {
	k := strings.ToLower(ref.String())
	if w.s.d != velox.MySQL {
		k = ref.String()
	}
	if st == nil {
		st = &tableState{ref: ref, made: true, cols: map[string]string{}}
	}
	w.tables[k] = st
}

// load reads st's notes that have a keep, once.
func (w *recreates) load(st *tableState) error {
	if st.read || st.made {
		return nil
	}
	st.read = true
	schema, notes, err := w.inspect([]TableRef{st.ref})
	if err != nil {
		return fmt.Errorf("migrate: %s: inspecting %s: %w", w.f.Path, st.ref, err)
	}
	if len(schema.Tables) > 0 {
		st.def = schema.Tables[0]
	}
	st.enums = enumCasts(schema)
	st.notes = slices.DeleteFunc(notes, func(n note) bool { return len(n.keeps) == 0 })
	return nil
}

func (w *recreates) inspect(refs []TableRef) (*Schema, []note, error) {
	if w.s.d == velox.MySQL {
		return inspectMySQL(w.ctx, w.s.conn, refs)
	}
	return inspectPostgres(w.ctx, w.s.conn, refs, nil)
}

// lost records a line, once, with the target that accepts it, unless a directive
// already does.
func (w *recreates) lost(ref TableRef, objects []string, target, line string) {
	for _, o := range append(objects, target) {
		for _, n := range w.spellings(ref, o) {
			if lossAllowed(w.f, n) || lossAllowed(w.file, n) {
				return
			}
		}
	}
	w.object = cmp.Or(w.object, ref.String())
	if !slices.Contains(w.lines, line) {
		w.lines = append(w.lines, line)
	}
	if !slices.Contains(w.targets, target) {
		w.targets = append(w.targets, target)
	}
}

// statement walks one statement.
func (w *recreates) statement(l *fileLinter) error {
	switch lead := l.upper(0); lead {
	case "USE":
		if w.s.d == velox.MySQL && len(l.ws) > 1 {
			w.cur = l.ws[1].text
		}
	case "RENAME":
		if l.upper(1) != "TABLE" {
			return nil
		}
		return w.renameTables(l)
	case "CREATE":
		return w.create(l)
	case "DROP":
		if l.upper(1) == "INDEX" {
			return w.dropIndex(l)
		}
		if l.upper(1) != "TABLE" {
			return nil
		}
		return w.dropTables(l)
	case "ALTER":
		if l.upper(1) == "TABLE" {
			return w.alter(l)
		}
		if l.upper(1) == "INDEX" && w.s.d == velox.Postgres {
			w.alterIndex(l)
		}
	case "EXECUTE", "CALL", "DO":
		if lead != "DO" || w.s.d == velox.Postgres {
			return w.opaque(l)
		}
	case "SET":
		if w.s.d == velox.Postgres && strings.EqualFold(l.wordAt(l.skip(l.skip(1, "LOCAL"), "SESSION")), "search_path") {
			return w.opaque(l)
		}
	}
	return nil
}

// renameTables walks RENAME TABLE a TO b[, …].
func (w *recreates) renameTables(l *fileLinter) error {
	for i := 2; ; {
		a, j, ok := w.tableAt(l, i)
		if !ok || l.upper(j) != "TO" {
			return w.opaque(l)
		}
		b, k, ok := w.tableAt(l, j+1)
		if !ok {
			return w.opaque(l)
		}
		if err := w.breaks(w.state(a), a, ""); err != nil {
			return err
		}
		w.rename(a, b)
		if !l.punct(k, ",") {
			return nil
		}
		i = k + 1
	}
}

// create walks a CREATE statement: a table it makes, a partitioned one, and
// an index.
func (w *recreates) create(l *fileLinter) error {
	i := 1
	for slices.Contains([]string{"TEMPORARY", "TEMP", "UNLOGGED", "GLOBAL", "LOCAL"}, l.upper(i)) {
		i++
	}
	if l.upper(i) == "TABLE" && l.upper(i+1) != "IF" {
		if raw, j, ok := l.tableRef(i + 1); ok && !l.punct(j, ".") { // made where the first schema is, not resolved
			ref := TableRef{Name: w.word(l, j-1)}
			if raw.Schema != "" {
				ref.Schema = w.word(l, i+1)
			}
			w.put(w.norm(ref), nil)
		}
	}
	if err := w.partitionedCreate(l); err != nil {
		return err
	}
	if err := w.myisamCreateIndex(l); err != nil {
		return err
	}
	w.createIndex(l)
	return nil
}

// myisamCreateIndex checks a MySQL CREATE INDEX against the table it is on.
func (w *recreates) myisamCreateIndex(l *fileLinter) error {
	if w.s.d != velox.MySQL || w.quiet || (l.upper(1) != "INDEX" && !slices.Contains([]string{"UNIQUE", "FULLTEXT", "SPATIAL"}, l.upper(1))) {
		return nil
	}
	j := 1
	for j < len(l.ws) && l.upper(j) != "ON" {
		j++
	}
	if ref, _, ok := w.tableAt(l, j+1); ok {
		return w.myisamOnline(l, w.state(ref), ref)
	}
	return nil
}

// dropTables walks DROP TABLE [IF EXISTS] a[, …].
func (w *recreates) dropTables(l *fileLinter) error {
	for i := l.skip(2, "IF", "EXISTS"); ; {
		ref, j, ok := w.tableAt(l, i)
		if !ok {
			return nil
		}
		if err := w.breaks(w.state(ref), ref, ""); err != nil {
			return err
		}
		if err := w.pgTableBreaks(w.state(ref), ref, true); err != nil {
			return err
		}
		w.put(ref, nil)
		if !l.punct(j, ",") {
			return nil
		}
		i = j + 1
	}
}

// wordAt is the i-th word's text.
func (l *fileLinter) wordAt(i int) string {
	if i < 0 || i >= len(l.ws) {
		return ""
	}
	return l.ws[i].text
}

// rename moves table a to b.
func (w *recreates) rename(a, b TableRef) {
	st := w.state(a)
	w.put(a, nil)
	w.put(b, st)
}

// opaque refuses a statement the walk cannot read, on a database with any
// attribute it could lose: it may be anything.
func (w *recreates) opaque(l *fileLinter) error {
	if w.quiet || w.read {
		return nil
	}
	w.read = true
	schema, notes, err := w.inspect(nil)
	if err != nil {
		return fmt.Errorf("migrate: %s: inspecting the database: %w", w.f.Path, err)
	}
	// The runner writes the history table; a migration does not.
	_, notes = without(schema, notes, w.s.cfg.Table)
	for _, n := range notes {
		w.unreadable(l, n, n.table)
	}
	return nil
}

// unreadable records that a statement that cannot be read may lose what n has.
func (w *recreates) unreadable(l *fileLinter, n note, ref TableRef) {
	for _, k := range n.keeps {
		w.lost(ref, nil, n.object, n.object+": "+k.what+", which a statement it cannot read may lose: "+l.lead())
	}
}

// lead is the first words of the statement, to name it.
func (l *fileLinter) lead() string {
	var out []string
	for i := 0; i < len(l.ws) && i < 6; i++ {
		out = append(out, l.ws[i].text)
	}
	return strings.Join(out, " ")
}

// alter walks ALTER TABLE's actions. A MySQL action reads its names as they
// stood when the statement began, as MySQL does, so that CHANGE a b, CHANGE b a
// swaps.
func (w *recreates) alter(l *fileLinter) error {
	i := l.skip(2, "IF", "EXISTS")
	if w.s.d == velox.Postgres {
		i = l.skip(i, "ONLY")
	}
	ref, i, ok := w.tableAt(l, i)
	if !ok {
		return w.opaque(l)
	}
	if l.punct(i, "*") {
		i++
	}
	st := w.state(ref)
	view := maps.Clone(st.cols)
	if w.s.d == velox.MySQL { // an action's DROP INDEX stands wherever in the list it is
		if !l.metadataOnly(i) {
			if err := w.myisamOnline(l, st, ref); err != nil {
				return err
			}
		}
		if err := w.mysqlIndexDrops(l, st, i); err != nil {
			return err
		}
	}
	for i < len(l.ws) {
		end, depth := i, 0
		for ; end < len(l.ws); end++ {
			if l.punct(end, "(") {
				depth++
			} else if l.punct(end, ")") {
				depth--
			} else if depth == 0 && l.punct(end, ",") {
				break
			}
		}
		var err error
		if w.s.d == velox.MySQL {
			st, ref, err = w.mysqlAction(l, st, ref, view, i, end)
		} else {
			st, ref, err = w.postgresAction(l, st, ref, view, i, end)
		}
		if err != nil {
			return err
		}
		if w.s.d == velox.Postgres {
			view = maps.Clone(st.cols)
		}
		i = end + 1
	}
	return w.defaultsSet(l, st)
}

// origin is what the column is in the database, by view.
func (w *recreates) origin(view map[string]string, name string) string {
	if o, ok := view[w.key(name)]; ok {
		return o
	}
	return w.key(name)
}

// notePart is the name a note of st is on.
func (st *tableState) notePart(n note) string {
	return strings.TrimPrefix(n.object, st.ref.String()+".")
}

// replaces checks a statement that replaces the column, in the database origin,
// and that writes [i, end) of it, which ref.name is afterwards. A type that holds
// no text has no collation to keep. A storage or compression can be set again by a
// statement of its own, as nothing else writes it.
func (w *recreates) replaces(l *fileLinter, st *tableState, ref TableRef, origin, name string, i, end int) error {
	if w.quiet || origin == "" {
		return nil
	}
	if err := w.load(st); err != nil {
		return err
	}
	for _, n := range st.notes {
		if n.constraint || w.key(st.notePart(n)) != origin {
			continue
		}
		if strings.EqualFold(name, st.notePart(n)) {
			name = st.notePart(n)
		}
		target := colTarget(ref, name)
		for _, k := range n.keeps {
			if l.writes(i, end, k.words) || slices.Contains(k.words, "COLLATE") && noCollation(l.upper(i)) || w.setsAgain(name, k.words) {
				continue
			}
			w.lost(ref, []string{n.object}, target, target+": "+k.what)
		}
	}
	if w.s.d == velox.MySQL {
		w.mysqlReplaced(l, st, ref, origin, name, i, end)
	} else {
		w.pgRetyped(l, st, ref, origin, name, i, end)
	}
	return nil
}

// noCollation reports whether a column of the type named by word has none.
func noCollation(word string) bool {
	return slices.Contains([]string{
		"SMALLINT", "INT", "INTEGER", "BIGINT", "INT2", "INT4", "INT8", "TINYINT", "MEDIUMINT",
		"NUMERIC", "DECIMAL", "REAL", "FLOAT", "FLOAT4", "FLOAT8", "DOUBLE", "BOOLEAN", "BOOL", "BIT",
		"DATE", "TIME", "TIMESTAMP", "TIMESTAMPTZ", "DATETIME", "YEAR", "UUID", "JSON", "JSONB", "BYTEA", "BLOB", "BINARY", "VARBINARY",
	}, word)
}

// unknown refuses an action it cannot read on st.
func (w *recreates) unknown(l *fileLinter, st *tableState, ref TableRef) error {
	if w.quiet {
		return nil
	}
	if err := w.load(st); err != nil {
		return err
	}
	for _, n := range st.notes {
		w.unreadable(l, n, ref)
	}
	return nil
}

// droppedAt records that a statement dropped the constraint named name.
func (w *recreates) droppedAt(st *tableState, name string) error {
	if w.quiet {
		return nil
	}
	if err := w.load(st); err != nil {
		return err
	}
	for _, n := range st.notes {
		if !n.constraint || w.key(st.notePart(n)) != w.key(name) {
			continue
		}
		d := droppedKey{name: name, note: n}
		for _, fk := range st.def.ForeignKeys {
			if w.key(fk.Name) == w.key(name) {
				d.cols = fk.Columns
			}
		}
		st.dropped = append(st.dropped, d)
	}
	return nil
}

// added checks an ADD of a constraint at i, against the ones the file dropped.
func (w *recreates) added(l *fileLinter, st *tableState, ref TableRef, i, end int) {
	if len(st.dropped) == 0 {
		return
	}
	j, name := i, ""
	if l.upper(j) == "CONSTRAINT" {
		j++
		if !slices.Contains([]string{"FOREIGN", "UNIQUE", "CHECK", "PRIMARY", "EXCLUDE"}, l.upper(j)) && j < end {
			name = w.word(l, j)
			j++
		}
	}
	var cols []string
	if l.upper(j) == "FOREIGN" && l.upper(j+1) == "KEY" {
		k := j + 2
		if !l.punct(k, "(") && k < end {
			name = cmp.Or(name, w.word(l, k))
			k++
		}
		if l.punct(k, "(") {
			for m := k + 1; m < end && !l.punct(m, ")"); m++ {
				if !l.punct(m, ",") {
					cols = append(cols, w.key(w.word(l, m)))
				}
			}
		}
	}
	st.dropped = slices.DeleteFunc(st.dropped, func(d droppedKey) bool {
		same := name != "" && w.key(name) == w.key(d.name)
		if !same && cols != nil && len(d.cols) > 0 {
			same = slices.EqualFunc(cols, d.cols, func(a, b string) bool { return a == w.key(b) })
		}
		if !same {
			return false
		}
		for _, k := range d.note.keeps {
			if !l.writes(i, end, k.words) {
				w.lost(ref, nil, d.note.object, d.note.object+": "+k.what+", and the statement that adds it again does not write it")
			}
		}
		return true
	})
}

// mysqlAction walks the action of [i, end), and returns the table as it is after.
func (w *recreates) mysqlAction(l *fileLinter, st *tableState, ref TableRef, view map[string]string, i, end int) (*tableState, TableRef, error) {
	switch act := l.upper(i); act {
	case "MODIFY", "CHANGE":
		return st, ref, w.mysqlModify(l, st, ref, view, i, end)
	case "RENAME":
		return w.mysqlRename(l, st, ref, view, i)
	case "ADD":
		w.mysqlAdd(l, st, ref, i, end)
	case "DROP":
		return st, ref, w.mysqlDrop(l, st, ref, view, i, end)
	case "CONVERT":
		return st, ref, w.mysqlConvert(st, ref, view)
	case "ALTER", "ALGORITHM", "LOCK", "COMMENT", "ENGINE", "AUTO_INCREMENT", "DEFAULT", "CHARACTER", "CHARSET", "COLLATE",
		"FORCE", "ORDER", "ROW_FORMAT", "KEY_BLOCK_SIZE", "STATS_PERSISTENT", "STATS_AUTO_RECALC", "STATS_SAMPLE_PAGES",
		"PACK_KEYS", "CHECKSUM", "MIN_ROWS", "MAX_ROWS", "AVG_ROW_LENGTH", "COMPRESSION", "ENCRYPTION", "ENABLE", "DISABLE",
		"DELAY_KEY_WRITE", "INSERT_METHOD", "TABLESPACE", "VALIDATION", "WITH", "WITHOUT":
	default:
		return st, ref, w.unknown(l, st, ref)
	}
	return st, ref, nil
}

// mysqlModify walks a MODIFY or CHANGE of a column at i, to end.
func (w *recreates) mysqlModify(l *fileLinter, st *tableState, ref TableRef, view map[string]string, i, end int) error {
	col, k, ok := w.columnAt(l, l.skip(i+1, "COLUMN"))
	if !ok {
		return w.unknown(l, st, ref)
	}
	name, origin := col, w.origin(view, col)
	if l.upper(i) == "CHANGE" {
		if k >= end || !l.isName(k) {
			return w.unknown(l, st, ref)
		}
		name = w.word(l, k)
		k++
		st.cols[w.key(col)] = ""
		st.cols[w.key(name)] = origin
		if w.key(col) != w.key(name) {
			if err := w.breaks(st, ref, origin); err != nil {
				return err
			}
		}
	}
	return w.replaces(l, st, ref, origin, name, k, end)
}

// mysqlRename walks a RENAME at i of a column, an index or the table, and
// returns the table as it is after.
func (w *recreates) mysqlRename(l *fileLinter, st *tableState, ref TableRef, view map[string]string, i int) (*tableState, TableRef, error) {
	switch l.upper(i + 1) {
	case "COLUMN":
		a, j, ok := w.columnAt(l, i+2)
		if !ok || l.upper(j) != "TO" {
			return st, ref, w.unknown(l, st, ref)
		}
		b, _, ok := w.columnAt(l, j+1)
		if !ok {
			return st, ref, w.unknown(l, st, ref)
		}
		origin := w.origin(view, a)
		st.cols[w.key(a)] = ""
		st.cols[w.key(b)] = origin
		return st, ref, w.breaks(st, ref, origin)
	case "INDEX", "KEY":
		return st, ref, nil
	}
	j := i + 1
	if l.upper(j) == "TO" || l.upper(j) == "AS" {
		j++
	}
	b, _, ok := w.tableAt(l, j)
	if !ok {
		return st, ref, w.unknown(l, st, ref)
	}
	if err := w.breaks(st, ref, ""); err != nil {
		return st, ref, err
	}
	w.rename(ref, b)
	return w.state(b), b, nil
}

// mysqlAdd walks an ADD at i, to end, of an index, a constraint or columns.
func (w *recreates) mysqlAdd(l *fileLinter, st *tableState, ref TableRef, i, end int) {
	switch l.upper(i + 1) {
	case "PARTITION":
	case "INDEX", "KEY", "FULLTEXT", "SPATIAL":
		w.mysqlIndexAdd(l, st, ref, i+1, end)
	case "CONSTRAINT", "UNIQUE", "PRIMARY", "FOREIGN", "CHECK":
		w.added(l, st, ref, i+1, end)
		w.mysqlIndexAdd(l, st, ref, i+1, end)
	default:
		w.mysqlAddColumns(l, st, l.skip(i+1, "COLUMN"), end)
	}
}

// mysqlAddColumns marks as new the column at j, or each of the
// parenthesised list at j, to end.
func (w *recreates) mysqlAddColumns(l *fileLinter, st *tableState, j, end int) {
	if !l.punct(j, "(") {
		if col, _, ok := w.columnAt(l, j); ok {
			st.cols[w.key(col)] = ""
		}
		return
	}
	depth := 0
	for k := j; k < end; k++ {
		switch {
		case l.punct(k, "("):
			depth++
		case l.punct(k, ")"):
			depth--
		case depth == 1 && (k == j+1 || l.punct(k-1, ",")) && l.isName(k):
			st.cols[w.key(w.word(l, k))] = ""
		}
	}
}

// mysqlDrop walks a DROP at i, to end, of a key, a constraint or a column.
func (w *recreates) mysqlDrop(l *fileLinter, st *tableState, ref TableRef, view map[string]string, i, end int) error {
	switch l.upper(i + 1) {
	case "INDEX", "KEY", "PRIMARY", "PARTITION":
		return nil
	case "FOREIGN":
		if l.upper(i+2) == "KEY" && i+3 < end {
			return w.droppedAt(st, w.word(l, i+3))
		}
		return nil
	case "CONSTRAINT", "CHECK":
		if i+2 < end {
			return w.droppedAt(st, w.word(l, i+2))
		}
		return nil
	}
	col, _, ok := w.columnAt(l, l.skip(i+1, "COLUMN"))
	if !ok {
		return nil
	}
	origin := w.origin(view, col)
	st.cols[w.key(col)] = ""
	if err := w.breaks(st, ref, origin); err != nil {
		return err
	}
	return w.shrunk(l, st, ref, origin)
}

// mysqlConvert walks a CONVERT TO: each column's collation the database
// holds and the model cannot is lost.
func (w *recreates) mysqlConvert(st *tableState, ref TableRef, view map[string]string) error {
	if w.quiet {
		return nil
	}
	if err := w.load(st); err != nil {
		return err
	}
	for _, n := range st.notes {
		origin := w.key(st.notePart(n))
		if gone, ok := view[origin]; n.constraint || ok && gone == "" {
			continue
		}
		target := colTarget(ref, st.notePart(n))
		for _, k := range n.keeps {
			if slices.Contains(k.words, "COLLATE") {
				w.lost(ref, []string{n.object}, target, target+": "+k.what)
			}
		}
	}
	return nil
}

// postgresAction walks the action of [i, end), and returns the table as it is
// after.
func (w *recreates) postgresAction(l *fileLinter, st *tableState, ref TableRef, view map[string]string, i, end int) (*tableState, TableRef, error) {
	switch l.upper(i) {
	case "ALTER":
		return st, ref, w.pgAlterColumn(l, st, ref, view, i, end)
	case "RENAME":
		return w.pgRename(l, st, ref, view, i, end)
	case "SET":
		if l.upper(i+1) == "SCHEMA" && i+2 < end {
			b := w.norm(TableRef{Schema: w.word(l, i+2), Name: ref.Name})
			if err := w.pgTableBreaks(st, ref, false); err != nil {
				return st, ref, err
			}
			w.rename(ref, b)
			return w.state(b), b, nil
		}
	case "ADD":
		switch l.upper(i + 1) {
		case "CONSTRAINT", "UNIQUE", "PRIMARY", "FOREIGN", "CHECK", "EXCLUDE":
			w.added(l, st, ref, i+1, end)
		default:
			j := l.skip(l.skip(i+1, "COLUMN"), "IF", "NOT", "EXISTS")
			if col, _, ok := w.columnAt(l, j); ok {
				st.cols[w.key(col)] = ""
			}
		}
	case "DROP":
		return st, ref, w.pgDrop(l, st, ref, view, i, end)
	case "VALIDATE", "RESET", "OWNER", "ENABLE", "DISABLE", "CLUSTER", "INHERIT", "NO", "OF", "NOT", "REPLICA", "FORCE", "ATTACH", "DETACH":
	default:
		return st, ref, w.unknown(l, st, ref)
	}
	return st, ref, nil
}

// pgAlterColumn walks an ALTER [COLUMN] at i, to end: a retype replaces the
// column.
func (w *recreates) pgAlterColumn(l *fileLinter, st *tableState, ref TableRef, view map[string]string, i, end int) error {
	col, k, ok := w.columnAt(l, l.skip(i+1, "COLUMN"))
	if !ok {
		return w.unknown(l, st, ref)
	}
	if l.upper(k) == "SET" && l.upper(k+1) == "DATA" {
		k += 2
	}
	if l.upper(k) != "TYPE" {
		return nil
	}
	to := end
	for m, depth := k+1, 0; m < end; m++ { // USING's COLLATE is not the column's
		if l.punct(m, "(") {
			depth++
		} else if l.punct(m, ")") {
			depth--
		} else if depth == 0 && l.upper(m) == "USING" {
			to = m
			break
		}
	}
	return w.replaces(l, st, ref, w.origin(view, col), col, k+1, to)
}

// pgRename walks a RENAME at i, to end, of a constraint, the table or a
// column, and returns the table as it is after.
func (w *recreates) pgRename(l *fileLinter, st *tableState, ref TableRef, view map[string]string, i, end int) (*tableState, TableRef, error) {
	switch l.upper(i + 1) {
	case "CONSTRAINT":
		return st, ref, nil
	case "TO":
		if i+2 >= end {
			return st, ref, w.unknown(l, st, ref)
		}
		b := TableRef{Schema: ref.Schema, Name: w.word(l, i+2)}
		if err := w.pgTableBreaks(st, ref, false); err != nil {
			return st, ref, err
		}
		w.rename(ref, b)
		return w.state(b), b, nil
	}
	a, j, ok := w.columnAt(l, l.skip(i+1, "COLUMN"))
	if !ok || l.upper(j) != "TO" {
		return st, ref, w.unknown(l, st, ref)
	}
	b, _, ok := w.columnAt(l, j+1)
	if !ok {
		return st, ref, w.unknown(l, st, ref)
	}
	origin := w.origin(view, a)
	if err := w.pgFunctionsBreak(st, ref, origin); err != nil {
		return st, ref, err
	}
	st.cols[w.key(a)] = ""
	st.cols[w.key(b)] = origin
	return st, ref, nil
}

// pgDrop walks a DROP at i, to end, of a constraint or a column.
func (w *recreates) pgDrop(l *fileLinter, st *tableState, ref TableRef, view map[string]string, i, end int) error {
	if l.upper(i+1) == "CONSTRAINT" {
		j := l.skip(i+2, "IF", "EXISTS")
		if j < end {
			return w.droppedAt(st, w.word(l, j))
		}
		return nil
	}
	j := l.skip(l.skip(i+1, "COLUMN"), "IF", "EXISTS")
	col, _, ok := w.columnAt(l, j)
	if !ok {
		return nil
	}
	if err := w.pgFunctionsBreak(st, ref, w.origin(view, col)); err != nil {
		return err
	}
	st.cols[w.key(col)] = ""
	return nil
}
