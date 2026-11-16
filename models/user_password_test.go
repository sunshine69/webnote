package models

import (
	"strconv"
	"testing"

	u "github.com/sunshine69/golang-tools/utils"
)

// Users whose password was changed through the edit user page while the bug was
// live have salt_length = 0 in the database and a hash built from an empty
// salt. They must still be able to log in, so verification has to recover that
// length from the hash instead of substituting the configured one.
func seedBrokenSaltUser(t *testing.T, email, password string) {
	t.Helper()
	seedUserNamed(t, email)
	// Hash exactly the way the bug did: empty salt, then persist salt_length 0.
	hash := u.ComputeHash(password, []byte{})
	if _, e := GetDB("").Exec(`UPDATE user SET passwd = $1, salt_length = 0 WHERE email = $2`,
		hash, email); e != nil {
		t.Fatalf("can not stage broken row: %v", e)
	}
}

// logInWithPassword - VerifyLogin demands a TOTP code on every login after the
// first, and the test users have no OTP secret, so the row is reset to a first
// login before each attempt. That isolates the password check: the IP whitelist
// would need the appconfig table, which the test database does not create.
func logInWithPassword(t *testing.T, email, password string) (*User, error) {
	t.Helper()
	if _, e := GetDB("").Exec(`UPDATE user SET last_login = 0, attempt_count = 0 WHERE email = $1`,
		email); e != nil {
		t.Fatalf("can not reset user for login: %v", e)
	}
	return VerifyLogin(email, password, "", "127.0.0.1:1234")
}

func TestVerifyLoginForBrokenSaltRow(t *testing.T) {
	seedBrokenSaltUser(t, "brokensalt@example.com", "oldpassword")

	if _, e := logInWithPassword(t, "brokensalt@example.com", "oldpassword"); e != nil {
		t.Fatalf("already affected user cannot log in: %v", e)
	}
	if _, e := logInWithPassword(t, "brokensalt@example.com", "wrongpassword"); e == nil {
		t.Errorf("wrong password accepted for broken-salt row")
	}
}

// TestEditUserPasswordKeepsSaltConsistent is the regression test for the report
// "change the password on the settings page, log out, then cannot log in
// anymore". DoEditUser builds a bare User{} from form values, so SaltLength is
// 0 there; SetUserPassword must not hash with an empty salt and then record a
// length different from the one it used.
// TestVerifyLoginForRewrittenSaltRow covers the worse half of the bug: the
// first failed login ran user.Save() after substituting the configured length,
// so the row ended up recording a salt length that its own hash does not have.
// Such accounts cannot be recovered by trusting salt_length, and are what an
// already locked out administrator has in the database.
func TestVerifyLoginForRewrittenSaltRow(t *testing.T) {
	seedBrokenSaltUser(t, "rewrittensalt@example.com", "oldpassword")
	// The failed login of the bug era rewrote the length to the configured one.
	if _, e := GetDB("").Exec(`UPDATE user SET salt_length = 12 WHERE email = $1`,
		"rewrittensalt@example.com"); e != nil {
		t.Fatalf("can not rewrite salt_length: %v", e)
	}

	if _, e := logInWithPassword(t, "rewrittensalt@example.com", "oldpassword"); e != nil {
		t.Fatalf("account corrupted by a failed login cannot log in: %v", e)
	}
	// A successful login has the plaintext, so the row is rewritten rather than
	// merely tolerated: the stored salt_length must now agree with the hash, and
	// the next login must not depend on the repair path.
	repaired := GetUser("rewrittensalt@example.com")
	if derived, _ := saltLengthFromHash(repaired.PasswordHash); int(repaired.SaltLength) != derived {
		t.Errorf("row left inconsistent: salt_length %d, hash says %d",
			repaired.SaltLength, derived)
	}
	if _, e := logInWithPassword(t, "rewrittensalt@example.com", "oldpassword"); e != nil {
		t.Errorf("login after repair fails: %v", e)
	}
	if _, e := logInWithPassword(t, "rewrittensalt@example.com", "wrongpassword"); e == nil {
		t.Errorf("wrong password accepted after repair")
	}
}

func TestEditUserPasswordKeepsSaltConsistent(t *testing.T) {
	usr := seedUserNamed(t, "saltfix@example.com")
	usr.SetUserPassword("1qa2ws")
	if _, e := logInWithPassword(t, "saltfix@example.com", "1qa2ws"); e != nil {
		t.Fatalf("initial password does not verify: %v", e)
	}

	// Exactly what the edit user form does for a password change.
	formData := User{Email: "saltfix@example.com", FirstName: "Salt", LastName: "Fix"}
	formData.SetUserPassword("brandnew")

	if _, e := logInWithPassword(t, "saltfix@example.com", "brandnew"); e != nil {
		t.Errorf("new password cannot be used to log in: %v", e)
	}
	if _, e := logInWithPassword(t, "saltfix@example.com", "1qa2ws"); e == nil {
		t.Errorf("old password still verifies after a change")
	}
}

// TestVerifyLoginLeavesHealthyRowAlone - a repair on login must not disturb a
// row that verifies at its own salt length, even when that length is not the
// configured one. Otherwise the first login would silently rehash users whose
// salt was set deliberately.
func TestVerifyLoginLeavesHealthyRowAlone(t *testing.T) {
	usr := seedUserNamed(t, "healthysalt@example.com")
	usr.SaltLength = 16
	usr.SetUserPassword("healthy")
	before := GetUser("healthysalt@example.com")
	if before.SaltLength != 16 {
		t.Fatalf("staged row has salt_length %d, want 16", before.SaltLength)
	}

	if _, e := logInWithPassword(t, "healthysalt@example.com", "healthy"); e != nil {
		t.Fatalf("login for a healthy row fails: %v", e)
	}
	after := GetUser("healthysalt@example.com")
	if after.SaltLength != before.SaltLength || after.PasswordHash != before.PasswordHash {
		t.Errorf("healthy row was rewritten on login: salt %d->%d",
			before.SaltLength, after.SaltLength)
	}
}

// TestSetUserPasswordPersistsUsedSaltLength guards the invariant the login path
// relies on: whatever salt length hashing used is the length stored with the
// row, so a later VerifyHash slices the salt out of the hash correctly.
func TestSetUserPasswordPersistsUsedSaltLength(t *testing.T) {
	for _, length := range []int8{0, 16} {
		email := "saltlen-" + strconv.Itoa(int(length)) + "@example.com"
		usr := seedUserNamed(t, email)
		usr.SaltLength = length
		usr.SetUserPassword("apassword")

		saved := GetUser(email)
		if saved.SaltLength == 0 {
			t.Errorf("length %d: salt_length stored as 0, login can never verify", length)
			continue
		}
		if !u.VerifyHash("apassword", saved.PasswordHash, int(saved.SaltLength)) {
			t.Errorf("length %d: stored hash does not verify with stored salt_length %d",
				length, saved.SaltLength)
		}
	}
}
