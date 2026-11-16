package models

import (
	"path/filepath"
	"testing"
)

// TestDBPATHFlagOverridesEnv - the -db flag must win over the DBPATH env var,
// including over the value GetDB cached from the env var when it was first
// called: main's init() reads config before the flags are parsed, so the cache
// is filled from the env var (or empty) and would otherwise be reused forever.
func TestDBPATHFlagOverridesEnv(t *testing.T) {
	envFile := filepath.Join(t.TempDir(), "from-env.db")
	flagFile := filepath.Join(t.TempDir(), "from-flag.db")

	// init()-time: the env var points at the env database and the first GetDB
	// caches it.
	t.Setenv("DBPATH", envFile)
	mark(t, envFile, "env")

	// main() has now resolved -db and republishes the path.
	t.Setenv("DBPATH", flagFile)
	mark(t, flagFile, "flag")

	if got := whichDB(t); got != "flag" {
		t.Fatalf("the database in use is %q, want the one named by -db", got)
	}
}

// mark - create the marker table in a file and note which flag pointed at it.
// Passing the path explicitly is how main passes -db, so this must not be
// affected by the package cache.
func mark(t *testing.T, file, name string) {
	t.Helper()
	DB := GetDB(file)
	defer DB.Close()
	if _, e := DB.Exec(`CREATE TABLE IF NOT EXISTS marker (name text)`); e != nil {
		t.Fatalf("can not create the marker table in %s: %v", file, e)
	}
	if _, e := DB.Exec(`DELETE FROM marker`); e != nil {
		t.Fatalf("can not clear the marker table in %s: %v", file, e)
	}
	if _, e := DB.Exec(`INSERT INTO marker (name) VALUES ($1)`, name); e != nil {
		t.Fatalf("can not mark %s: %v", file, e)
	}
}

// whichDB - the marker of the database an empty path resolves to, which is how
// every model function opens the database.
func whichDB(t *testing.T) string {
	t.Helper()
	DB := GetDB("")
	defer DB.Close()
	var name string
	if e := DB.QueryRow(`SELECT name FROM marker`).Scan(&name); e != nil {
		t.Fatalf("can not read which database is in use: %v", e)
	}
	return name
}
