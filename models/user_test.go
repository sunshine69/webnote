package models

import (
	"log"
	"testing"

	u "github.com/sunshine69/golang-tools/utils"
)

// TestUser - create a user, read it back by email and by id, then check the
// password. Runs against the throwaway database created by TestMain.
func TestUser(t *testing.T) {
	user := UserNew(User{
		FirstName: "Steve",
		LastName:  "Kieu",
		Email:     "msh.computing@gmail.com",
	})
	if user.ID == 0 {
		t.Fatalf("user was not saved")
	}

	if GetUser("msh.computing@gmail.com") == nil {
		t.Fatalf("GetUser can not find the user by email")
	}
	u2 := GetUserByID(user.ID)
	if u2 == nil || u2.Email != user.Email {
		t.Fatalf("GetUserByID returned the wrong user: %v", u2)
	}

	u2.SaltLength = 16
	u2.SetUserPassword("1qa2ws")
	if !u.VerifyHash("1qa2ws", u2.PasswordHash, int(u2.SaltLength)) {
		t.Fatalf("VerifyHash rejected the password just set")
	}
	log.Printf("user id %d - email %s\n", u2.ID, u2.Email)
}
