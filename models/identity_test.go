package models

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMain - these identity tests need a real database (users, permissions), so
// point the models package at a throwaway sqlite file and create the schema.
func TestMain(m *testing.M) {
	dbPath := filepath.Join(os.TempDir(), "webnote-identity-test.db")
	os.Remove(dbPath)
	DBPATH = dbPath
	SetupAppDatabase()
	code := m.Run()
	os.Remove(dbPath)
	os.Exit(code)
}

// signHS256 - build a token the way the jwt tool does: base64url without padding.
func signHS256(t *testing.T, header, payload map[string]interface{}, secret string) string {
	t.Helper()
	b := func(v map[string]interface{}) string {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	Unsigned := b(header) + "." + b(payload)
	sig := hmac.New(sha256.New, []byte(secret))
	sig.Write([]byte(Unsigned))
	return Unsigned + "." + strings.TrimRight(base64.URLEncoding.EncodeToString(sig.Sum(nil)), "=")
}

func seedUser(t *testing.T) *User {
	t.Helper()
	return seedUserNamed(t, "jwt-test@example.com")
}

// seedUserNamed - create a user with a specific email, so a test can point a
// token at the exact user it is about.
func seedUserNamed(t *testing.T, email string) *User {
	t.Helper()
	user := UserNew(User{
		Email:      email,
		FirstName:  "Jwt",
		LastName:   "Tester",
		GroupNames: "unit-test-group",
	})
	if user.ID == 0 {
		t.Fatalf("seed user was not saved")
	}
	return user
}

func TestIdentityFromJWTRequiresUserClaim(t *testing.T) {
	secret := "unit-test-secret"
	ident, err := IdentityFromJWT(signHS256(t, map[string]interface{}{"alg": "HS256", "typ": "JWT"},
		map[string]interface{}{"sub": "not-an-email", "iat": time.Now().Unix()}, secret), secret, "")
	if err == nil {
		t.Fatalf("token without a user claim was accepted: %+v", ident)
	}
	if !strings.Contains(err.Error(), "no user claim") {
		t.Fatalf("unexpected error: %v", err)
	}
	if ident != nil {
		t.Fatalf("identity returned alongside an error")
	}
}

func TestIdentityFromJWTRejectsUnknownUser(t *testing.T) {
	secret := "unit-test-secret"
	_, err := IdentityFromJWT(signHS256(t, map[string]interface{}{"alg": "HS256", "typ": "JWT"},
		map[string]interface{}{"user": "ghost@nowhere.com"}, secret), secret, "")
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("unknown user token error = %v, want it to be rejected", err)
	}
}

func TestIdentityFromJWTMapstoUser(t *testing.T) {
	seedUser(t)
	secret := "unit-test-secret"
	// Every accepted claim name must resolve to the same database user.
	for _, claim := range []string{"user", "email", "useremail", "sub"} {
		token := signHS256(t, map[string]interface{}{"alg": "HS256", "typ": "JWT"},
			map[string]interface{}{claim: "jwt-test@example.com"}, secret)
		ident, err := IdentityFromJWT("Bearer "+token, secret, "")
		if err != nil {
			t.Fatalf("claim %q: %v", claim, err)
		}
		if ident.UserID == 0 {
			t.Fatalf("claim %q: UserID is 0, the token would be treated as anonymous", claim)
		}
		if ident.Username != "jwt-test@example.com" {
			t.Fatalf("claim %q: username %q", claim, ident.Username)
		}
		if ident.AuthMethod != "jwt" || ident.User.AuthMethod != "jwt" {
			t.Fatalf("claim %q: auth method %q/%q, want jwt", claim, ident.AuthMethod, ident.User.AuthMethod)
		}
		if ident.DisplayName != "Jwt Tester" {
			t.Fatalf("claim %q: display name %q", claim, ident.DisplayName)
		}
	}
}

func TestIdentityFromJWTRejectsBadSignature(t *testing.T) {
	seedUser(t)
	token := signHS256(t, map[string]interface{}{"alg": "HS256", "typ": "JWT"},
		map[string]interface{}{"user": "jwt-test@example.com"}, "wrong-secret")
	if _, err := IdentityFromJWT(token, "unit-test-secret", ""); err == nil {
		t.Fatalf("token signed with another secret was accepted")
	}
}

func TestIdentityFromJWTRejectsExpired(t *testing.T) {
	seedUser(t)
	secret := "unit-test-secret"
	token := signHS256(t, map[string]interface{}{"alg": "HS256", "typ": "JWT"},
		map[string]interface{}{"user": "jwt-test@example.com", "exp": time.Now().Add(-time.Hour).Unix()}, secret)
	if _, err := IdentityFromJWT(token, secret, ""); err == nil {
		t.Fatalf("expired token was accepted")
	}
}

func TestIdentityFromJWTRejectsMissingKey(t *testing.T) {
	token := signHS256(t, map[string]interface{}{"alg": "HS256", "typ": "JWT"},
		map[string]interface{}{"user": "jwt-test@example.com"}, "unit-test-secret")
	if _, err := IdentityFromJWT(token, "", ""); err == nil {
		t.Fatalf("HS256 token accepted when no key is configured")
	}
}

func TestIdentityFromJWTRejectsNoneAlgorithm(t *testing.T) {
	b := func(v map[string]interface{}) string {
		raw, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	token := b(map[string]interface{}{"alg": "none", "typ": "JWT"}) + "." +
		b(map[string]interface{}{"user": "jwt-test@example.com"}) + "."
	if _, err := IdentityFromJWT(token, "unit-test-secret", ""); err == nil {
		t.Fatalf("alg:none token was accepted")
	}
}

// TestVerifyJWTClaimsIsUserAgnostic - the /proxy route only needs "a token this
// server signed", so VerifyJWTClaims validates signature and exp/iat but does not
// require the token to name a webnote user. IdentityFromJWT does require it.
func TestVerifyJWTClaimsIsUserAgnostic(t *testing.T) {
	secret := "unit-test-secret"
	header := map[string]interface{}{"alg": "HS256", "typ": "JWT"}

	noUser := signHS256(t, header, map[string]interface{}{"iat": time.Now().Unix()}, secret)
	claims, err := VerifyJWTClaims("Bearer "+noUser, secret, "")
	if err != nil {
		t.Fatalf("proxy style token rejected: %v", err)
	}
	if _, ok := claims["iat"]; !ok {
		t.Fatalf("claims came back empty: %v", claims)
	}
	if _, err := IdentityFromJWT(noUser, secret, ""); err == nil {
		t.Fatalf("IdentityFromJWT accepted a token with no user claim")
	}

	expired := signHS256(t, header, map[string]interface{}{"exp": time.Now().Add(-time.Hour).Unix()}, secret)
	if _, err := VerifyJWTClaims(expired, secret, ""); err == nil {
		t.Fatalf("expired token passed VerifyJWTClaims")
	}
}

func TestAnonymousIdentityIsWorldReadOnly(t *testing.T) {
	anon := AnonymousIdentity()
	if anon.UserID != 0 {
		t.Fatalf("anonymous UserID = %d, want 0", anon.UserID)
	}
	if anon.User == nil {
		t.Fatalf("anonymous identity has no User, handlers would nil-deref")
	}
	note := NoteNew(Note{Object: Object{Permission: 5, AuthorID: 1}}) // 5 = world read
	if !CheckPerm(note.Object, anon.UserID, "r") {
		t.Fatalf("anonymous should be able to read a world-read note")
	}
	if CheckPerm(note.Object, anon.UserID, "w") {
		t.Fatalf("anonymous should not be able to write a world-read note")
	}
	note.Permission = 1 // owner only
	if CheckPerm(note.Object, anon.UserID, "r") {
		t.Fatalf("anonymous should not be able to read a private note")
	}
}

// TestIdentityFromJWTPerUserSecret - when a user has their own jwt_secret, only
// that secret authenticates their tokens; the shared server key no longer does.
func TestIdentityFromJWTPerUserSecret(t *testing.T) {
	shared := "shared-server-key"
	own := "the-users-own-secret"
	user := seedUserNamed(t, "peruser@example.com")
	user.SetJWTSecret(own)

	claims := map[string]interface{}{"user": "peruser@example.com"}
	header := map[string]interface{}{"alg": "HS256", "typ": "JWT"}

	// The user's own secret works.
	ident, err := IdentityFromJWT(signHS256(t, header, claims, own), shared, "")
	if err != nil {
		t.Fatalf("token signed with the user's own secret rejected: %v", err)
	}
	if ident.Username != "peruser@example.com" {
		t.Fatalf("identity = %q", ident.Username)
	}

	// The shared key must NOT authenticate a user who has their own secret -
	// otherwise the secret would not be per-user in any meaningful sense.
	if _, err := IdentityFromJWT(signHS256(t, header, claims, shared), shared, ""); err == nil {
		t.Fatal("token signed with the shared key accepted for a user that has a personal secret")
	}

	// Another user's secret cannot forge this user's token.
	if _, err := IdentityFromJWT(signHS256(t, header, claims, "someone-elses-secret"), shared, ""); err == nil {
		t.Fatal("token signed with an unrelated secret accepted")
	}

	// Clearing the secret returns the user to the shared key.
	user.SetJWTSecret("")
	if _, err := IdentityFromJWT(signHS256(t, header, claims, shared), shared, ""); err != nil {
		t.Fatalf("after clearing the secret the shared key should work again: %v", err)
	}
	if _, err := IdentityFromJWT(signHS256(t, header, claims, own), shared, ""); err == nil {
		t.Fatal("the old personal secret still authenticates after it was cleared")
	}
}

// TestVerifyJWTClaimsPerUserSecret - /proxy validates a token without requiring a
// webnote user, but a token that DOES name a user with a personal secret is still
// checked against that secret.
func TestVerifyJWTClaimsPerUserSecret(t *testing.T) {
	shared := "shared-server-key"
	user := seedUserNamed(t, "proxy-user@example.com")
	user.SetJWTSecret("proxy-secret")

	header := map[string]interface{}{"alg": "HS256", "typ": "JWT"}
	claims := map[string]interface{}{"user": "proxy-user@example.com"}

	if _, err := VerifyJWTClaims(signHS256(t, header, claims, "proxy-secret"), shared, ""); err != nil {
		t.Fatalf("proxy token with the user's secret rejected: %v", err)
	}
	if _, err := VerifyJWTClaims(signHS256(t, header, claims, shared), shared, ""); err == nil {
		t.Fatal("proxy token signed with the shared key accepted for a user that has a personal secret")
	}

	// A token naming nobody still falls back to the shared key.
	anon := map[string]interface{}{"sub": "some-client-id"}
	if _, err := VerifyJWTClaims(signHS256(t, header, anon, shared), shared, ""); err != nil {
		t.Fatalf("tokenless-of-user claim should fall back to the shared key: %v", err)
	}
}
