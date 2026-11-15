package app

import (
	"database/sql"
	"os"
	"testing"

	m "github.com/sunshine69/webnote-go/models"
)

// legacyWebnoteDB - the sqlite file the old python webnote used. The migration
// only makes sense on the machine that still has it.
const legacyWebnoteDB = "/home/stevek/webnote.sqlite3"

func TestSetupCredSchema(t *testing.T) {
	// TestMain already ran SetupSchema against the throwaway database; check the
	// tables are really there.
	DB := m.GetDB("")
	defer DB.Close()
	for _, table := range []string{"credential", "url", "url_cred"} {
		var name string
		q := `SELECT name FROM sqlite_master WHERE type='table' AND name=$1`
		if e := DB.QueryRow(q, table).Scan(&name); e != nil {
			t.Fatalf("table %s is missing: %v", table, e)
		}
	}
}

func TestCredModel(t *testing.T) {
	// Create one cred/url pair, read it back through a search, then clean up.
	// Same shape as DoCredAdd uses: CredentialNew and UrlCredNew take objects.
	user := m.UserNew(m.User{
		Email:      "cred-test@example.com",
		FirstName:  "Cred",
		LastName:   "Tester",
		GroupNames: "cred-test-group",
	})

	u := UrlNew("https://note.inxuanthuy.com/")
	if u.Id == 0 {
		t.Fatalf("UrlNew did not return an id")
	}

	c := CredentialNew(&Credential{
		User_id:       user.ID,
		Cred_username: "mylogin",
		Cred_password: "somepassword1",
	})
	if c.Id <= 0 {
		t.Fatalf("CredentialNew did not persist the credential (id %d)", c.Id)
	}

	uc := UrlCredNew(&UrlCred{
		Cred_id: c.Id,
		Url_id:  u.Id,
		Note:    "Test credential only first",
		Qrlink:  "none",
	})
	if uc.Id <= 0 {
		t.Fatalf("UrlCredNew did not persist the url/cred pair (id %d)", uc.Id)
	}
	if uc.Credential == nil || uc.Credential.Cred_username != "mylogin" {
		t.Fatalf("UrlCred did not load back its credential: %v", uc.Credential)
	}
	if uc.Url == nil || uc.Url.Url != "https://note.inxuanthuy.com/" {
		t.Fatalf("UrlCred did not load back its url: %v", uc.Url)
	}

	ucs := SearchCredentials("inxuanthuy", user.ID)
	if ucs == nil || len(*ucs) == 0 {
		t.Fatalf("SearchCredentials found nothing for 'inxuanthuy'")
	}

	uc.Delete()
	u.Delete()
	c.Delete()
}

// TestMigrateCred - copies credentials out of the legacy python database.
func TestMigrateCred(t *testing.T) {
	if _, e := os.Stat(legacyWebnoteDB); e != nil {
		t.Skipf("legacy webnote database %s is not present", legacyWebnoteDB)
	}
	DB1, e := sql.Open("sqlite3", "file:"+legacyWebnoteDB)
	if e != nil {
		t.Fatalf("open legacy db: %v", e)
	}
	defer DB1.Close()

	q := `SELECT
	uc.note,
	uc.qrlink,
	c.cred_username,
	c.cred_password,
	u.url
	FROM webnote_urlcredential as uc, webnote_credential as c, webnote_url as u
	WHERE uc.cred_id = c.id AND uc.url_id = u.id`
	rows, e := DB1.Query(q)
	if e != nil {
		t.Fatalf("query legacy db: %v", e)
	}
	defer rows.Close()

	migrated := 0
	for rows.Next() {
		var note, qrlink, username, password, url sql.NullString
		if e := rows.Scan(&note, &qrlink, &username, &password, &url); e != nil {
			t.Fatalf("scanning: %v", e)
		}
		if !url.Valid || !username.Valid || !password.Valid {
			continue
		}
		u := UrlNew(url.String)
		c := CredentialNew(&Credential{User_id: int64(1), Cred_username: username.String, Cred_password: password.String})
		uc := UrlCredNew(&UrlCred{Cred_id: c.Id, Url_id: u.Id, Note: note.String, Qrlink: qrlink.String})
		if uc.Id <= 0 {
			t.Fatalf("migrated row was not saved for url %s", url.String)
		}
		migrated++
	}
	t.Logf("migrated %d credential rows", migrated)
}
