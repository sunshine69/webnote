package models

import (
	"os"
	"testing"
)

// TestMigrate - Migrate() reads the legacy python webnote database from a fixed
// path and bails out with mlog.FatalIfError (which exits the process) when that
// file is missing, so it can only run on the machine that has it.
func TestMigrate(t *testing.T) {
	const legacyDB = "/home/stevek/webnote.sqlite3"
	if _, e := os.Stat(legacyDB); e != nil {
		t.Skipf("legacy webnote database %s is not present", legacyDB)
	}
	Migrate()
}
