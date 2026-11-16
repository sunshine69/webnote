package models

import (
	"database/sql"
	"fmt"
	"os"
	"sort"
)

// schemaSnapshot - map of table name to its sorted column list, read straight
// from sqlite_master. Used to work out, and report, what a migration actually
// changed instead of just claiming success.
func schemaSnapshot(db *sql.DB) (map[string][]string, error) {
	rows, e := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'
		AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()

	var tables []string
	for rows.Next() {
		var name string
		if e := rows.Scan(&name); e != nil {
			return nil, e
		}
		tables = append(tables, name)
	}
	rows.Close() // release the read lock before the per-table queries below

	snapshot := map[string][]string{}
	for _, t := range tables {
		crows, e := db.Query(`SELECT name FROM pragma_table_info(?)`, t)
		if e != nil {
			return nil, e
		}
		var columns []string
		for crows.Next() {
			var column string
			if e := crows.Scan(&column); e != nil {
				crows.Close()
				return nil, e
			}
			columns = append(columns, column)
		}
		crows.Close()
		sort.Strings(columns)
		snapshot[t] = columns
	}
	return snapshot, nil
}

// MigrateDatabaseSchema - bring a database file created by an older webnote up
// to the schema this build expects.
//
// SetupAppDatabase only runs under -setup, so an existing database never sees
// the tables or columns added since it was created: queries against them fail
// with errors like "no such column: jwt_secret". The schema statements are all
// CREATE TABLE IF NOT EXISTS plus ALTER TABLE only when a column is genuinely
// absent, so running them again is safe and no data is touched.
func MigrateDatabaseSchema() error {
	dbFile := DBPATH
	if dbFile == "" {
		dbFile = os.Getenv("DBPATH")
	}
	if dbFile == "" {
		return fmt.Errorf("no database specified: pass -db path-to-db")
	}
	if _, e := os.Stat(dbFile); e != nil {
		// Refuse instead of letting the DDL quietly create an empty database,
		// which would look like a successful migration of the wrong path.
		return fmt.Errorf("database not found: %s", dbFile)
	}
	if os.Getenv("DB_STORAGE_ON_CIFS") == "true" {
		// SetupAppDatabase builds the schema in /tmp and then copies that file
		// over DBPATH to work around CIFS locking, which on an existing database
		// would replace it with an empty one.
		return fmt.Errorf("DB_STORAGE_ON_CIFS is set: migrating in that mode would replace %s with an empty database, so it is refused", dbFile)
	}

	DB := GetDB(dbFile)
	before, e := schemaSnapshot(DB)
	DB.Close()
	if e != nil {
		return fmt.Errorf("can not read the current schema of %s: %w", dbFile, e)
	}
	if len(before) == 0 {
		return fmt.Errorf("%s is not a webnote database: it has no tables (use -setup to create one)", dbFile)
	}

	SetupAppDatabase()

	DB = GetDB(dbFile)
	after, e := schemaSnapshot(DB)
	DB.Close()
	if e != nil {
		return fmt.Errorf("can not read the schema of %s after migrating: %w", dbFile, e)
	}

	var added []string
	for table, columns := range after {
		known := map[string]bool{}
		for _, c := range before[table] {
			known[c] = true
		}
		for _, c := range columns {
			if !known[c] {
				added = append(added, fmt.Sprintf("%s.%s", table, c))
			}
		}
	}
	sort.Strings(added)
	for _, a := range added {
		fmt.Printf("added %s\n", a)
	}
	if len(added) == 0 {
		fmt.Printf("%s is already at the current schema (%d tables)\n", dbFile, len(after))
		return nil
	}
	fmt.Printf("migrated %s: %d table/column(s) added, no data changed\n", dbFile, len(added))
	return nil
}
