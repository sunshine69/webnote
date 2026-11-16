package models

import (
	"testing"
)

// TestCreatePublicReadUserPasswordIsRandom - the public read user exists only
// to own public-read objects, so it must not carry the shared default password
// that ships with the admin account.
func TestCreatePublicReadUserPasswordIsRandom(t *testing.T) {
	const email = "public_read_user@gonote.com"

	CreatePublicReadUser()
	first := GetUser(email)
	if first == nil {
		t.Fatalf("CreatePublicReadUser did not create %s", email)
	}
	if first.PasswordHash == "" {
		t.Fatalf("%s was created without a password hash", email)
	}

	// The shared default password must not authenticate it.
	if first.VerifyPassword("1qa2ws") {
		t.Fatalf("%s still accepts the default password", email)
	}

	// Creating it again must produce a different hash, which is only possible
	// if the password is generated rather than a constant.
	CreatePublicReadUser()
	second := GetUser(email)
	if second == nil {
		t.Fatalf("the user disappeared after being created again")
	}
	if second.PasswordHash == first.PasswordHash {
		t.Fatalf("%s password is not random: the hash is unchanged", email)
	}
	if second.VerifyPassword("1qa2ws") {
		t.Fatalf("%s accepts the default password after being recreated", email)
	}
}
