package models

import (
	"path/filepath"
	"testing"
)

// TestSetupAppDatabaseIsIdempotent - the schema DDL runs again on every -setup
// run, so it must not destroy what is already there. It used to
// "DELETE FROM ngroup" and re-insert the three default groups, which on a
// database with foreign keys enabled (the sqlite_foreign_keys build tag, which
// is how the release binaries are built) fails outright with
// "FOREIGN KEY constraint failed" because user_group rows still reference the
// groups - and without the tag it silently deleted the user's own groups and
// their memberships.
func TestSetupAppDatabaseIsIdempotent(t *testing.T) {
	dbFile := filepath.Join(t.TempDir(), "setup.db")
	useDatabase(t, dbFile)

	SetupAppDatabase()
	if got := count(t, `SELECT count(*) FROM ngroup`); got != 3 {
		t.Fatalf("the fresh database has %d groups, want the 3 defaults", got)
	}

	// The way a real install differs from a fresh one: a group the user added
	// and memberships pointing at it.
	for _, q := range []string{
		`INSERT INTO ngroup (name, description) VALUES ('work', 'work group')`,
		`INSERT INTO user_group (user_id, group_id)
			SELECT 1, id FROM ngroup WHERE name = 'work'`,
	} {
		if _, e := GetDB(dbFile).Exec(q); e != nil {
			t.Fatalf("can not prepare the database: %v", e)
		}
	}

	SetupAppDatabase()

	if got := count(t, `SELECT count(*) FROM ngroup`); got != 4 {
		t.Fatalf("after a second setup the database has %d groups, want 4: "+
			"the user's groups must survive", got)
	}
	if got := count(t, `SELECT count(*) FROM ngroup WHERE name = 'work'`); got != 1 {
		t.Fatalf("the 'work' group is missing after a second setup")
	}
	if got := count(t, `SELECT count(*) FROM user_group`); got != 1 {
		t.Fatalf("the memberships were dropped: %d rows, want 1", got)
	}
}

// count - one number from the database under test.
func count(t *testing.T, q string) int {
	t.Helper()
	var n int
	if e := GetDB("").QueryRow(q).Scan(&n); e != nil {
		t.Fatalf("%q: %v", q, e)
	}
	return n
}
