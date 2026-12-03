package migrate

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/syssam/velox"
)

// A session is the one connection a run holds, checked against the
// directory's Config.
type session struct {
	conn     *sql.Conn
	pool     *sql.DB // the connection's pool, for recording a failure when the connection is gone
	d        velox.Dialect
	cfg      Config
	db       string        // MySQL: DATABASE() at open
	schema   string        // PostgreSQL: current_schema() at open
	sqlMode  string        // MySQL: @@SESSION.sql_mode
	wasMode  string        // MySQL: what strict found, when it changed it
	modeSet  bool          // MySQL: strict changed it
	later    []File        // the files to run after the one running
	lockWait int64         // MySQL: @@SESSION.lock_wait_timeout when the run began
	wait     time.Duration // SQLite: how long BEGIN IMMEDIATE waits, and busy_timeout
	busyWas  int64         // SQLite: the connection's busy_timeout before open set it
	given    pgSession     // PostgreSQL: the session as open was given it
	keeper   *sql.Conn     // SQLite: what keeps a shared database in memory open past conn
	tidy     bool          // conn goes back to the pool: Up refused it untouched, and its database is that connection
	held     bool          // SQLite: conn is a pool of one's, its database in memory, and goes back to the pool set as open found it
	notify   func(string)  // Up's: passes on what stops nothing
}

// say passes on what stops nothing.
func (s *session) say(note string) {
	if s.notify != nil {
		s.notify(note)
	}
}

// pgSession is what a PostgreSQL session was set to by SET: its settings
// whose source is the session, by name, and its role ("none" for none).
type pgSession struct {
	settings map[string]string
	role     string
}

// wrap is err, from what the runner was doing, as "migrate: <what>: <err>".
// When ctx is done, the error also wraps ctx's own, so errors.Is finds
// context.Canceled or context.DeadlineExceeded. ErrLockWait and this
// package's error types are returned as they are.
func wrap(ctx context.Context, what string, err error) error {
	if err == nil {
		return nil
	}
	if cerr := ctx.Err(); cerr != nil {
		if errors.Is(err, cerr) {
			return fmt.Errorf("migrate: %s: %w", what, err)
		}
		return fmt.Errorf("migrate: %s: %w: %w", what, cerr, err)
	}
	_, isError := errors.AsType[*Error](err)
	_, isChecksum := errors.AsType[*ChecksumError](err)
	_, isDirty := errors.AsType[*DirtyError](err)
	if errors.Is(err, ErrLockWait) || isError || isChecksum || isDirty {
		return err
	}
	return fmt.Errorf("migrate: %s: %w", what, err)
}

// refuseSession is a refusal of the connection.
func refuseSession(format string, args ...any) error {
	return &Error{Code: "session", Reason: fmt.Sprintf(format, args...)}
}

// notAnswering is the refusal of a connection whose database answers err
// to a query of d's, with err as its cause.
func notAnswering(d velox.Dialect, err error) error {
	return &Error{
		Code:   "session",
		Reason: fmt.Sprintf("the database does not answer as %s, velox.json's dialect: %v", dialectName(d), err),
		cause:  err,
	}
}

// dialectName is d as its documentation names it.
func dialectName(d velox.Dialect) string {
	switch d {
	case velox.Postgres:
		return "PostgreSQL"
	case velox.MySQL:
		return "MySQL"
	case velox.SQLite:
		return "SQLite"
	}
	return d.String()
}

// open takes one connection and checks it: it answers as cfg.Dialect, at its
// minimum version, and on PostgreSQL with standard_conforming_strings on.
// It then puts the session in UTC. On SQLite it first sets busy_timeout to
// wait, before any statement that reads the database: a writer committing
// keeps every reader out, the check's query too.
// Its refusals are *Error with Code "session".
func open(ctx context.Context, db *sql.DB, cfg Config, wait time.Duration) (*session, error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, wrap(ctx, "taking a connection", err)
	}
	s := &session{conn: conn, pool: db, d: cfg.Dialect, cfg: cfg}
	if s.d == velox.SQLite {
		if err := s.busyWait(ctx, wait); err != nil {
			s.close()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, notAnswering(s.d, err)
		}
	}
	if err := s.check(ctx); err != nil {
		s.close()
		return nil, err
	}
	if s.d == velox.Postgres {
		if s.given, err = s.pgSession(ctx); err != nil {
			s.close()
			return nil, wrap(ctx, "reading the session's settings", err)
		}
	}
	if err := s.utc(ctx); err != nil {
		s.close()
		return nil, wrap(ctx, "setting the session's time zone", err)
	}
	return s, nil
}

// utc puts the session in UTC, so a file's time literals mean one instant
// whatever the server's zone, the zone Inspect reads them in. The session
// is discarded at close, so the zone never reaches the pool.
func (s *session) utc(ctx context.Context) error {
	var q string
	switch s.d {
	case velox.Postgres:
		q = `SET TimeZone = 'UTC'`
	case velox.MySQL:
		q = `SET time_zone = '+00:00'`
	default:
		return nil // SQLite has no session zone
	}
	_, err := s.conn.ExecContext(ctx, q)
	return err
}

// reset puts the session back as open was given it, after a file. On
// PostgreSQL a setting the file changed gets its value back, one it set
// that the session had not set is RESET, and so is the role; then UTC, and
// standard_conforming_strings is checked again. On MySQL it is the database
// open read (USE, when a file changed it), the sql_mode open read, then UTC,
// and the files still to run are checked against the mode read back.
func (s *session) reset(ctx context.Context, next []File) error {
	switch s.d {
	case velox.Postgres:
		if err := s.pgRestore(ctx); err != nil {
			return err
		}
		if err := s.utc(ctx); err != nil {
			return err
		}
		var scs string
		if err := s.conn.QueryRowContext(ctx, `SELECT current_setting('standard_conforming_strings')`).Scan(&scs); err != nil {
			return err
		}
		if scs != "on" {
			return refuseSession("standard_conforming_strings is %s after setting the session back; turn it on for migrating", scs)
		}
		return nil
	case velox.MySQL:
		var db sql.NullString
		if err := s.conn.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&db); err != nil {
			return err
		}
		if !db.Valid || db.String != s.db {
			if _, err := s.conn.ExecContext(ctx, "USE "+s.q(s.db)); err != nil {
				return err
			}
		}
		if _, err := s.conn.ExecContext(ctx, "SET SESSION sql_mode = ?", s.sqlMode); err != nil {
			return err
		}
		if err := s.conn.QueryRowContext(ctx, "SELECT @@SESSION.sql_mode").Scan(&s.sqlMode); err != nil {
			return err
		}
		if err := s.checkModes(next); err != nil {
			return err
		}
	}
	return s.utc(ctx)
}

// pgSession reads what the session was set to by SET.
func (s *session) pgSession(ctx context.Context) (pgSession, error) {
	p := pgSession{settings: map[string]string{}}
	rows, err := s.conn.QueryContext(ctx, `SELECT name, setting FROM pg_settings WHERE source = 'session'`)
	if err != nil {
		return p, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name, setting string
		if err := rows.Scan(&name, &setting); err != nil {
			return p, err
		}
		p.settings[name] = setting
	}
	if err := rows.Err(); err != nil {
		return p, err
	}
	err = s.conn.QueryRowContext(ctx, `SELECT current_setting('role')`).Scan(&p.role)
	return p, err
}

// pgRestore puts back what of s.given a file changed: a setting's value
// with set_config, a setting the session had not set with RESET, the role
// with SET ROLE or RESET ROLE.
func (s *session) pgRestore(ctx context.Context) error {
	now, err := s.pgSession(ctx)
	if err != nil {
		return err
	}
	var qs []string
	var args [][]any
	for _, name := range slices.Sorted(maps.Keys(now.settings)) {
		if _, ok := s.given.settings[name]; !ok {
			qs, args = append(qs, "RESET "+s.q(name)), append(args, nil)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(s.given.settings)) {
		if v, ok := now.settings[name]; !ok || v != s.given.settings[name] {
			qs, args = append(qs, "SELECT set_config($1, $2, false)"), append(args, []any{name, s.given.settings[name]})
		}
	}
	if now.role != s.given.role {
		q := "RESET ROLE"
		if s.given.role != "none" {
			q = "SET ROLE " + s.q(s.given.role)
		}
		qs, args = append(qs, q), append(args, nil)
	}
	for i, q := range qs {
		if _, err := s.conn.ExecContext(ctx, q, args[i]...); err != nil {
			return fmt.Errorf("%s: %w", q, err)
		}
	}
	return nil
}

// check is open's checks of the connection.
func (s *session) check(ctx context.Context) error {
	var version string
	var err error
	switch s.d {
	case velox.Postgres:
		var scs string
		err = s.conn.QueryRowContext(ctx, `SELECT current_setting('server_version_num'), current_setting('standard_conforming_strings'), coalesce(current_schema(), '')`).Scan(&version, &scs, &s.schema)
		if err == nil && scs != "on" {
			return refuseSession("standard_conforming_strings is %s; turn it on for migrating, or a literal's backslashes would be stored otherwise", scs)
		}
		if err == nil && s.schema == "" {
			return refuseSession("the connection has no current schema; set search_path")
		}
	case velox.MySQL:
		var db sql.NullString
		err = s.conn.QueryRowContext(ctx, `SELECT @@version, DATABASE(), @@SESSION.sql_mode, @@SESSION.lock_wait_timeout`).Scan(&version, &db, &s.sqlMode, &s.lockWait)
		if err == nil && (!db.Valid || db.String == "") {
			return refuseSession("the connection has no database; name one in the DSN")
		}
		s.db = db.String
	case velox.SQLite:
		err = s.conn.QueryRowContext(ctx, `SELECT sqlite_version()`).Scan(&version)
	default:
		return refuseSession("no dialect %s", s.d)
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return notAnswering(s.d, err)
	}
	return checkVersion(s.d, version)
}

// strict adds STRICT_ALL_TABLES to the session's sql_mode on MySQL, where it is
// missing: without it an ALTER cuts a string, turns a NULL into 0 or ”, or empties
// an enum value, and reports success. It stays on through reset, between files, and
// no server setting changes.
func (s *session) strict(ctx context.Context) error {
	if s.d != velox.MySQL || slices.Contains(strings.Split(strings.ToUpper(s.sqlMode), ","), "STRICT_ALL_TABLES") {
		return nil
	}
	was := s.sqlMode
	if _, err := s.conn.ExecContext(ctx, `SET SESSION sql_mode = CONCAT_WS(',', NULLIF(@@SESSION.sql_mode, ''), 'STRICT_ALL_TABLES')`); err != nil {
		return wrap(ctx, "turning on strict mode", err)
	}
	if err := s.conn.QueryRowContext(ctx, "SELECT @@SESSION.sql_mode").Scan(&s.sqlMode); err != nil {
		return wrap(ctx, "reading sql_mode", err)
	}
	s.wasMode, s.modeSet = was, true
	return nil
}

// unstrict gives the connection back its sql_mode.
func (s *session) unstrict(ctx context.Context) {
	if s.modeSet {
		s.undo(ctx, "SET SESSION sql_mode = '"+s.wasMode+"'")
	}
}

// checkModes refuses, on MySQL, a session whose sql_mode would read one of
// files' literals otherwise: NO_BACKSLASH_ESCAPES, a literal holding a
// backslash; ANSI_QUOTES, a "…" literal. Every file is checked before the
// first runs.
func (s *session) checkModes(files []File) error {
	if s.d != velox.MySQL {
		return nil
	}
	for _, f := range files {
		if err := s.modeRefusal(f.Path+" holds", f.backslash, f.dquote); err != nil {
			return err
		}
	}
	return nil
}

// createModes is checkModes of Create's statements, plan's, read as one
// file.
func (s *session) createModes(plan *Plan) error {
	if s.d != velox.MySQL {
		return nil
	}
	var src strings.Builder
	for _, sc := range plan.Scripts {
		for _, st := range sc.Statements {
			src.WriteString(st.SQL)
			src.WriteString(";\n")
		}
	}
	sp := splitter{d: s.d, src: src.String()}
	if err := sp.run(); err != nil {
		return err
	}
	return s.modeRefusal("Create's statements hold", sp.backslash, sp.dquote)
}

// modeRefusal is the refusal of the session's sql_mode for what holds a
// backslash in a literal, or a "…" literal: holds is its subject and verb,
// as "0002_b.sql holds".
func (s *session) modeRefusal(holds string, backslash, dquote bool) error {
	modes := strings.Split(strings.ToUpper(s.sqlMode), ",")
	switch {
	case backslash && slices.Contains(modes, "NO_BACKSLASH_ESCAPES"):
		return refuseSession("%s a backslash in a literal, which NO_BACKSLASH_ESCAPES would store as two; turn the mode off for migrating", holds)
	case dquote && slices.Contains(modes, "ANSI_QUOTES"):
		return refuseSession("%s a \"…\" literal, which ANSI_QUOTES would read as a name; turn the mode off for migrating", holds)
	}
	return nil
}

// close closes the connection; it never returns to the pool. A file may
// change any setting of the session, and a failed clean-up may leave the
// lock or the run's settings on it, so none of it reaches the application's
// other connections.
//
// A held connection, the one connection of a pool whose database is in
// memory, goes back to the pool instead: closing it would end the database.
// Create alone holds one, and runs only its own statements on it, so what it
// set back is all that changed: no transaction, and busy_timeout as open
// found it.
func (s *session) close() {
	if s.held {
		s.undo(context.Background(), "ROLLBACK") // fails, as it should, with no transaction
		s.undo(context.Background(), fmt.Sprintf("PRAGMA busy_timeout = %d", s.busyWas))
		_ = s.conn.Close()
		return
	}
	if s.tidy {
		_ = s.conn.Close()
		return
	}
	discard(s.conn)
	if s.keeper != nil {
		_ = s.keeper.Close()
	}
}

// probeTable is what lasting makes, for another connection to look for.
const probeTable = "velox_migrate_memory_probe"

// lasting refuses a SQLite database in memory that ends with the session's
// connection: who, Up or Create, would apply to it, report success and
// leave nothing. A second connection of the pool that sees a table made on
// the first shares the database, a shared-cache one, and is held to the end
// of the run. The pool's connection, which may hold the application's only
// copy, goes back untouched.
//
// Create accepts a pool of one connection, as velox.Connect opens SQLite:
// the database is that connection's, and Create hands it back to the pool
// (held) rather than closing it. Up, which runs files that may change the
// connection in any way, does not.
func (s *session) lasting(ctx context.Context, who string) error {
	if s.d != velox.SQLite {
		return nil
	}
	var file string
	if err := s.conn.QueryRowContext(ctx, `SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&file); err != nil {
		return wrap(ctx, "reading the database's file", err)
	}
	if file != "" {
		return nil
	}
	refuse := func() error {
		s.undo(ctx, fmt.Sprintf("PRAGMA busy_timeout = %d", s.busyWas))
		s.tidy = true
		return refuseSession("%s", memoryRefusal(who))
	}
	if s.pool.Stats().MaxOpenConnections == 1 {
		if who == "Create" {
			s.held = true
			return nil
		}
		return refuse()
	}
	c, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	other, err := s.pool.Conn(c)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return refuse()
	}
	if _, err := s.conn.ExecContext(ctx, "CREATE TABLE "+probeTable+" (x integer)"); err != nil {
		_ = other.Close()
		return wrap(ctx, "looking for a second connection to the database in memory", err)
	}
	var shared int
	err = other.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE name = ?`, probeTable).Scan(&shared)
	if _, derr := s.conn.ExecContext(ctx, "DROP TABLE "+probeTable); err == nil {
		err = derr
	}
	if err != nil {
		_ = other.Close()
		return wrap(ctx, "looking for a second connection to the database in memory", err)
	}
	if shared == 0 {
		discard(other) // a database of its own, which nothing wants
		return refuse()
	}
	s.keeper = other
	return nil
}

// memoryRefusal is lasting's reason for refusing a database in memory to
// who, Up or Create.
func memoryRefusal(who string) string {
	if who == "Create" {
		return "the SQLite database is in memory and no other connection of the pool shares it, so Create would make the tables in one connection's database, which the application may never see; " +
			"name a file, use a shared-cache database (file:x?mode=memory&cache=shared), or give the pool one connection: velox.Connect's SQLite pool has one, or call db.SetMaxOpenConns(1)"
	}
	return "the SQLite database is in memory, which ends with this connection, so Up would leave nothing; " +
		"name a file, or open a shared-cache database (file:x?mode=memory&cache=shared) with sql.Open and velox.Open, in a pool of two or more connections " +
		"(velox.Connect's SQLite pool has one); migrate.Create makes a schema's tables in a pool of one"
}

// discard closes conn so that it never returns to the pool.
func discard(conn *sql.Conn) {
	_ = conn.Raw(func(any) error { return driver.ErrBadConn })
	_ = conn.Close()
}

// undo runs a clean-up statement, though ctx is gone. A failure is left to
// close, which discards the connection with whatever it holds.
func (s *session) undo(ctx context.Context, q string, args ...any) {
	c, cancel := cleanup(ctx)
	defer cancel()
	_, _ = s.conn.ExecContext(c, q, args...)
}

// The minimum versions.
const minPostgres = 140000

var (
	minMySQL  = [3]int{8, 4, 0}
	minSQLite = [3]int{3, 35, 0}
)

// checkVersion refuses a server below PostgreSQL 14 (server_version_num),
// MySQL 8.4 (@@version; MariaDB refused) or SQLite 3.35 (sqlite_version()).
func checkVersion(d velox.Dialect, v string) error {
	switch d {
	case velox.Postgres:
		n, err := strconv.Atoi(v)
		if err != nil {
			return refuseSession("PostgreSQL's server_version_num %q is not a number", v)
		}
		if n < minPostgres {
			name := strconv.Itoa(n / 10000) // 10 and later: the major version alone
			if n < 100000 {
				name += "." + strconv.Itoa(n/100%100)
			}
			return refuseSession("the server is PostgreSQL %s; migrate needs 14 or later", name)
		}
	case velox.MySQL:
		if strings.Contains(strings.ToLower(v), "mariadb") {
			return refuseSession("the server is MariaDB %s; migrate needs MySQL 8.4 or later", v)
		}
		n, ok := triple(v)
		if !ok {
			return refuseSession("MySQL's version %q is not <major>.<minor>.<patch>", v)
		}
		if less(n, minMySQL) {
			return refuseSession("the server is MySQL %s; migrate needs 8.4 or later", v)
		}
	case velox.SQLite:
		n, ok := triple(v)
		if !ok {
			return refuseSession("SQLite's version %q is not <major>.<minor>.<patch>", v)
		}
		if less(n, minSQLite) {
			return refuseSession("the library is SQLite %s; migrate needs 3.35 or later", v)
		}
	default:
		return refuseSession("no dialect %s", d)
	}
	return nil
}

// triple reads the leading "<major>.<minor>.<patch>" of v, which may go on
// with a suffix, as "8.0.36-log".
func triple(v string) ([3]int, bool) {
	var n [3]int
	parts := strings.SplitN(v, ".", 3)
	if len(parts) != 3 {
		return n, false
	}
	if i := strings.IndexFunc(parts[2], func(r rune) bool { return r < '0' || r > '9' }); i >= 0 {
		parts[2] = parts[2][:i]
	}
	for i, p := range parts {
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 {
			return n, false
		}
		n[i] = x
	}
	return n, true
}

func less(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// lockName is MySQL's lock: "velox_migrate_" and the first 16 hex digits of
// the SHA-256 of "<database>.<table>". GET_LOCK is server-wide, so the name
// holds the database; it is hashed to stay within MySQL's 64 characters.
func lockName(database, table string) string {
	h := sha256.Sum256([]byte(database + "." + table))
	return "velox_migrate_" + hex.EncodeToString(h[:8])
}

// lockKey is PostgreSQL's advisory lock: the first 8 bytes of the SHA-256 of
// "<schema>.<table>", the history table's schema and name, big-endian.
// Advisory locks are per database, and two schemas of one, each with its own
// history, migrate apart.
func lockKey(schema, table string) int64 {
	h := sha256.Sum256([]byte(schema + "." + table))
	return int64(binary.BigEndian.Uint64(h[:8]))
}

// cleanup is a context for undoing what a run did, though its own context
// is gone.
func cleanup(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
}

// lock takes the migration lock, waiting at most wait and while ctx lives;
// a timeout is ErrLockWait. A wait of 0 or less does not wait: the lock is
// tried once. On SQLite it sets busy_timeout to wait for the run, and each
// file's BEGIN IMMEDIATE is the lock.
func (s *session) lock(ctx context.Context, wait time.Duration) (unlock func(), err error) {
	const what = "taking the migration lock"
	wait = max(wait, 0)
	switch s.d {
	case velox.Postgres:
		key := lockKey(s.schema, s.cfg.Table)
		var ok bool
		if wait == 0 {
			err = s.conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&ok)
		} else {
			ok, err = s.pgWaitLock(ctx, key, wait)
		}
		switch {
		case err != nil:
			return nil, wrap(ctx, what, err)
		case !ok:
			return nil, ErrLockWait
		}
		return func() { s.undo(ctx, `SELECT pg_advisory_unlock($1)`, key) }, nil
	case velox.MySQL:
		name := lockName(s.db, s.cfg.Table)
		var got sql.NullInt64
		if err := s.conn.QueryRowContext(ctx, `SELECT GET_LOCK(?, ?)`, name, waitSeconds(wait)).Scan(&got); err != nil {
			return nil, wrap(ctx, what, err)
		}
		switch {
		case !got.Valid:
			return nil, fmt.Errorf("migrate: %s: GET_LOCK(%q) returned NULL", what, name)
		case got.Int64 != 1:
			return nil, ErrLockWait
		}
		return func() { s.undo(ctx, `SELECT RELEASE_LOCK(?)`, name) }, nil
	case velox.SQLite:
		if wait != s.wait {
			if _, err := s.conn.ExecContext(ctx, fmt.Sprintf("PRAGMA busy_timeout = %d", waitMillis(wait))); err != nil {
				return nil, wrap(ctx, what, err)
			}
			s.wait = wait
		}
		return func() { s.undo(ctx, fmt.Sprintf("PRAGMA busy_timeout = %d", s.busyWas)) }, nil
	}
	return nil, refuseSession("no dialect %s", s.d)
}

// pgWaitLock tries PostgreSQL's advisory lock key until the session holds it or
// wait has passed. Each try is a statement of its own, and the session waits
// between them in no transaction. A session waiting in pg_advisory_lock holds a
// snapshot, and a CREATE INDEX CONCURRENTLY of the run that holds the lock waits
// at its end for every older snapshot: a deadlock, which PostgreSQL broke by
// cancelling one of the two, the build as often as not.
func (s *session) pgWaitLock(ctx context.Context, key int64, wait time.Duration) (bool, error) {
	deadline := time.Now().Add(min(wait, 100*365*24*time.Hour))
	pause := 10 * time.Millisecond
	for {
		var ok bool
		if err := s.conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&ok); err != nil || ok {
			return ok, err
		}
		left := time.Until(deadline)
		if left <= 0 {
			return false, nil
		}
		t := time.NewTimer(min(pause, left))
		select {
		case <-ctx.Done():
			t.Stop()
			return false, ctx.Err()
		case <-t.C:
		}
		pause = min(2*pause, 500*time.Millisecond)
	}
}

// busyWait notes the connection's busy_timeout and sets it to wait: SQLite
// then waits that long for a writer, from the session's first query on.
// Neither statement reads the database, so neither is busy.
func (s *session) busyWait(ctx context.Context, wait time.Duration) error {
	wait = max(wait, 0)
	if err := s.conn.QueryRowContext(ctx, `PRAGMA busy_timeout`).Scan(&s.busyWas); err != nil {
		return err
	}
	if _, err := s.conn.ExecContext(ctx, fmt.Sprintf("PRAGMA busy_timeout = %d", waitMillis(wait))); err != nil {
		return err
	}
	s.wait = wait
	return nil
}

// waitMillis is a lock wait in milliseconds, rounded up, and at most
// 2147483647, the most PostgreSQL's lock_timeout and SQLite's busy_timeout
// take.
func waitMillis(d time.Duration) int64 {
	return min(ceilDiv(max(d, 0), time.Millisecond), math.MaxInt32)
}

// pgLockTimeout is d as a value of PostgreSQL's lock_timeout: '<n>ms', in
// waitMillis's range.
func pgLockTimeout(d time.Duration) string { return fmt.Sprintf("'%dms'", waitMillis(d)) }

// waitSeconds is a lock wait in whole seconds, rounded up, and at most
// 2147483647, for MySQL's GET_LOCK.
func waitSeconds(d time.Duration) int64 { return min(ceilDiv(max(d, 0), time.Second), math.MaxInt32) }

// ceilDiv is d in units, rounded up, for d of 0 or more.
func ceilDiv(d, unit time.Duration) int64 {
	n := d / unit
	if d%unit != 0 {
		n++
	}
	return int64(n)
}

// sqliteBusy reports SQLITE_BUSY, or one of its extended codes.
func sqliteBusy(err error) bool {
	code, ok := velox.DriverCode(err)
	if !ok {
		return false
	}
	n, cerr := strconv.Atoi(code)
	return cerr == nil && n&0xff == 5
}

// begin starts a file's transaction. On SQLite it is BEGIN IMMEDIATE, tried
// again until the lock wait has passed, so that a cancelled ctx ends the
// wait at once (SQLite's own busy wait does not see it); a database still
// busy is ErrLockWait.
func (s *session) begin(ctx context.Context) error {
	if s.d != velox.SQLite {
		_, err := s.conn.ExecContext(ctx, "BEGIN")
		return err
	}
	if _, err := s.conn.ExecContext(ctx, "PRAGMA busy_timeout = 0"); err != nil {
		return err
	}
	defer s.undo(ctx, fmt.Sprintf("PRAGMA busy_timeout = %d", waitMillis(s.wait)))
	deadline := time.Now().Add(s.wait)
	for {
		_, err := s.conn.ExecContext(ctx, "BEGIN IMMEDIATE")
		if !sqliteBusy(err) {
			return err
		}
		left := time.Until(deadline)
		if left <= 0 {
			return ErrLockWait
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(min(left, 10*time.Millisecond)):
		}
	}
}

// rollback ends a failed transaction, though ctx is gone.
func (s *session) rollback(ctx context.Context) { s.undo(ctx, "ROLLBACK") }
