package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	m "github.com/sunshine69/webnote-go/models"
)

// TestMain - the credential tables live in the same database as the notes, so
// point the app package at a throwaway sqlite file and run the cred app schema
// against it.
func TestMain(m2 *testing.M) {
	dbPath := filepath.Join(os.TempDir(), "webnote-cred-test.db")
	os.Remove(dbPath)
	os.Setenv("DBPATH", dbPath)
	m.SetupAppDatabase()

	rec := httptest.NewRecorder()
	var w http.ResponseWriter = rec
	SetupSchema(&w, httptest.NewRequest("GET", "/credsetup", nil))
	if rec.Code >= 400 {
		panic("SetupSchema failed")
	}

	code := m2.Run()
	os.Remove(dbPath)
	os.Exit(code)
}
