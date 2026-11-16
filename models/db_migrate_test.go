package models

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// useDatabase - point the package at another database file for one test, the way
// main.go does with -db, and put the previous one back afterwards.
func useDatabase(t *testing.T, dbFile string) {
	t.Helper()
	t.Setenv("DBPATH", dbFile)
	saved := DBPATH
	DBPATH = dbFile
	t.Cleanup(func() { DBPATH = saved })
}

// TestMigrateDatabaseSchema - a database created by an older webnote is missing
// the tables and columns added since, and every command fails with "no such
// column"/"no such table" until they are added. Migrating must add them, leave
// the existing rows alone, and do nothing the second time.
func TestMigrateDatabaseSchema(t *testing.T) {
	dbFile := filepath.Join(t.TempDir(), "old-webnote.db")

	// Build an "old" database by hand: a user table without the jwt_secret
	// column, and no note_revision / andrewaccount tables.
	DB := GetDB(dbFile)
	for _, q := range []string{
		`CREATE TABLE appconfig (key text, val text)`,
		`INSERT INTO appconfig (key, val) VALUES ('admin_email', 'old@example.com')`,
		`CREATE TABLE user (
			id integer NOT NULL PRIMARY KEY,
			f_name text, l_name text, email text, address text,
			h_phone text, w_phone text, m_phone text, extra_info text,
			last_attempt integer, attempt_count integer, last_login integer,
			pref_id integer, passwd text, totp_passwd text, salt_length integer)`,
		// webnote has always written empty strings rather than NULLs into the
		// user columns, so the old row is built the same way.
		`INSERT INTO user (id, f_name, l_name, email, address, h_phone, w_phone,
			m_phone, extra_info, last_attempt, attempt_count, last_login, pref_id,
			passwd, totp_passwd, salt_length)
			VALUES (1, 'Old', 'User', 'old@example.com', '', '', '', '', '',
				0, 0, 0, 0, 'hash-from-the-old-build', '', 12)`,
	} {
		if _, e := DB.Exec(q); e != nil {
			DB.Close()
			t.Fatalf("can not build the old database: %v", e)
		}
	}
	DB.Close()

	if hasColumn(t, dbFile, "user", "jwt_secret") {
		t.Fatalf("the test database already has user.jwt_secret")
	}
	if hasTable(t, dbFile, "note_revision") {
		t.Fatalf("the test database already has note_revision")
	}

	useDatabase(t, dbFile)

	if e := MigrateDatabaseSchema(); e != nil {
		t.Fatalf("MigrateDatabaseSchema failed: %v", e)
	}

	if !hasColumn(t, dbFile, "user", "jwt_secret") {
		t.Fatalf("user.jwt_secret was not added")
	}
	for _, table := range []string{"note_revision", "andrewaccount", "note", "attachment", "note_comment"} {
		if !hasTable(t, dbFile, table) {
			t.Fatalf("table %q was not created", table)
		}
	}

	// A migrated NOT NULL column needs its default, otherwise reading the row
	// fails the same way it did before the migration.
	if e := GetDB(dbFile).QueryRow(
		`SELECT jwt_secret FROM user WHERE email = 'old@example.com'`).Scan(new(string)); e != nil {
		t.Fatalf("the migrated column can not be read: %v", e)
	}

	// The old row must survive and be readable the way the code reads it.
	if u := GetUser("old@example.com"); u == nil {
		t.Fatalf("the existing user row was lost")
	} else if u.PasswordHash != "hash-from-the-old-build" || u.SaltLength != 12 {
		t.Fatalf("the existing user row was changed: hash %q salt %d", u.PasswordHash, u.SaltLength)
	}
	if v := GetConfig("admin_email", ""); v != "old@example.com" {
		t.Fatalf("the appconfig row was lost or changed: %q", v)
	}

	if e := MigrateDatabaseSchema(); e != nil {
		t.Fatalf("MigrateDatabaseSchema failed on the second run: %v", e)
	}
}

// TestMigrateDatabaseSchemaRefuses - a migration must never create or replace a
// database behind the operator's back.
func TestMigrateDatabaseSchemaRefuses(t *testing.T) {
	// A path that does not exist is refused rather than silently created empty.
	missing := filepath.Join(t.TempDir(), "does-not-exist.db")
	useDatabase(t, missing)
	if e := MigrateDatabaseSchema(); e == nil {
		t.Fatalf("migrating a missing database was reported as a success")
	}
	if _, e := os.Stat(missing); e == nil {
		t.Fatalf("migrating a missing database created %s", missing)
	}

	// No database at all is refused.
	useDatabase(t, "")
	if e := MigrateDatabaseSchema(); e == nil {
		t.Fatalf("migrating with no database specified was reported as a success")
	}

	// In CIFS mode the schema is built in /tmp and then copied over DBPATH,
	// which on an existing database would replace it with an empty one.
	dbFile := filepath.Join(t.TempDir(), "cifs-webnote.db")
	DB := GetDB(dbFile)
	if _, e := DB.Exec(`CREATE TABLE appconfig (key text, val text)`); e != nil {
		DB.Close()
		t.Fatalf("can not build the test database: %v", e)
	}
	DB.Close()
	useDatabase(t, dbFile)
	t.Setenv("DB_STORAGE_ON_CIFS", "true")
	if e := MigrateDatabaseSchema(); e == nil {
		t.Fatalf("migrating in CIFS mode was reported as a success")
	}
	if hasTable(t, dbFile, "note") {
		t.Fatalf("the refused CIFS migration still changed the database")
	}
}

func hasColumn(t *testing.T, dbFile, table, column string) bool {
	t.Helper()
	DB, e := sql.Open("sqlite3", dbFile)
	if e != nil {
		t.Fatalf("open %s: %v", dbFile, e)
	}
	defer DB.Close()
	var found int
	q := `SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`
	if e := DB.QueryRow(q, table, column).Scan(&found); e != nil {
		t.Fatalf("can not inspect %s.%s: %v", table, column, e)
	}
	return found > 0
}

func hasTable(t *testing.T, dbFile, table string) bool {
	t.Helper()
	DB, e := sql.Open("sqlite3", dbFile)
	if e != nil {
		t.Fatalf("open %s: %v", dbFile, e)
	}
	defer DB.Close()
	var found int
	q := `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`
	if e := DB.QueryRow(q, table).Scan(&found); e != nil {
		t.Fatalf("can not inspect tables of %s: %v", dbFile, e)
	}
	return found > 0
}
