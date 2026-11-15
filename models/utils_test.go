package models

import (
	"testing"

	u "github.com/sunshine69/golang-tools/utils"
)

// TestVerifyPass - password hashing round trip. MakeSalt/ComputeHash/VerifyHash
// live in golang-tools now, same as models/user.go uses them.
func TestVerifyPass(t *testing.T) {
	pass := u.MakePassword(32)
	salt := u.MakeSalt(16)
	hash := u.ComputeHash(pass, *salt)
	if !u.VerifyHash(pass, hash, 16) {
		t.Fatalf("VerifyHash rejected the hash it just made")
	}
	if u.VerifyHash(pass+"x", hash, 16) {
		t.Fatalf("VerifyHash accepted a wrong password")
	}
}

func TestMakePass(t *testing.T) {
	p := u.MakePassword(32)
	if len(p) != 32 {
		t.Fatalf("MakePassword(32) returned %d characters", len(p))
	}
	t.Logf("generated password: %s", p)
}

func TestCheckIP(t *testing.T) {
	if !CheckUserIPInWhiteList("52.62.137.194", "192.168.0.0/24, 127.0.0.1/8, 52.62.137.194/32") {
		t.Fatalf("52.62.137.194 should be inside the whitelist")
	}
	if CheckUserIPInWhiteList("8.8.8.8", "192.168.0.0/24, 127.0.0.1/8") {
		t.Fatalf("8.8.8.8 should be outside the whitelist")
	}
}
