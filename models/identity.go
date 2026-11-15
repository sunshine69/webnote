package models

import (
	"fmt"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

// Identity - Who is performing the current request.
// There are two ways to be authorized:
//  1. the normal login session (cookie). IdentityFromSession returns a real *User.
//  2. a JWT token in the "Authorization: Bearer <token>" header (same JWTKey as the
//     /proxy route). IdentityFromJWT returns a synthesized User so that permission
//     checks and the templates keep working exactly as with a session.
//
// An anonymous identity has UserID == 0, which is what CheckPerm treats as
// "not logged in" (only World-Read objects can be read).
type Identity struct {
	// UserID is what CheckPerm needs. For a session or a JWT carrying a "user"
	// claim this is the real user id in the database.
	UserID int64
	// Username is the display name: session username, JWT "sub", or email.
	Username string
	// AuthMethod is "session" or "jwt".
	AuthMethod string
	// User is a real user row for session / JWT-with-user-claim. nil for a
	// token that only carries a subject, which has no group membership.
	User *User
	// DisplayName is what the templates put into "user". Never nil so the
	// {{ if .user }} / {{ eq .user.ID 0 }} checks keep working.
	DisplayName string
}

// AnonymousIdentity - nobody, only world read access. User is an empty user
// (ID 0) so callers can always pass identity.User to templates / CheckPerm.
func AnonymousIdentity() *Identity {
	return &Identity{DisplayName: "", AuthMethod: "none", User: &User{AuthMethod: "none"}}
}

// IdentityFromSession - the logged in user of this request, or nil when nobody
// is logged in. Same logic as GetCurrentUser.
func IdentityFromSession(username string) *Identity {
	if username == "" {
		return nil
	}
	user := GetUser(username)
	if user == nil {
		return nil
	}
	return &Identity{
		UserID:      user.ID,
		Username:    username,
		AuthMethod:  "session",
		User:        user,
		DisplayName: username,
	}
}

// IdentityFromJWT - validate a JWT (HS256 or RS256, signed with the configured
// key(s)) and turn it into the Identity of a real database user. The token never
// grants more than a login session would: permissions are still enforced through
// CheckPerm, but every operation runs as that user - so search, view, add and
// edit/delete behave exactly like the same user logged in.
//
// The token MUST name a user. Accepted claim names (first one found wins):
//   - "user", "email", "useremail": the user's email
//   - "sub": used as the email when it looks like one
//
// If no claim names a user, or that user is not in the database, the token is
// rejected.
//   - "exp"/"iat": checked by jwt.Parse when present.
func IdentityFromJWT(tokenString, jwtKey, jwtRSAPublicKey string) (*Identity, error) {
	claims, err := VerifyJWTClaims(tokenString, jwtKey, jwtRSAPublicKey)
	if err != nil {
		return nil, err
	}

	// The token must identify a database user, otherwise it is rejected: all
	// operations run as that user (ownership + group membership come from the
	// user row, exactly like a login session).
	email := jwtClaimEmail(claims)
	if email == "" {
		return nil, fmt.Errorf(`jwt token has no user claim (need "user", "email", "useremail" or an email "sub")`)
	}
	user := GetUser(email)
	if user == nil {
		return nil, fmt.Errorf("jwt user %q does not exist", email)
	}

	display := strings.TrimSpace(user.FirstName + " " + user.LastName)
	if display == "" {
		display = email
	}
	ident := &Identity{
		UserID:      user.ID,
		Username:    email,
		AuthMethod:  "jwt",
		User:        user,
		DisplayName: display,
	}
	ident.User.DisplayName = display
	ident.User.AuthMethod = "jwt"
	return ident, nil
}

// VerifyJWTClaims - validate the signature and the exp/iat/nbf times of a token
// and return its claims, without checking that the named user exists.
// IdentityFromJWT builds on this; the /proxy route uses it directly because that
// endpoint only ever needed "a token this server can verify", not a webnote user.
//
// The HMAC key is chosen per user: jwt.Parse hands the keyfunc the already
// parsed (but not yet verified) claims, so when the token names a user that has
// their own jwt_secret we verify against THAT secret and nothing else - which is
// what makes the secret per-user, another user's secret cannot forge it. When the
// token names no user, or names a user with no secret of their own, we fall back
// to the shared jwtKey (API_KEY) so setups that never opted in keep working.
// RS256 has no per-user notion (the server only ever holds the public key), so it
// keeps using the global key.
func VerifyJWTClaims(tokenString, jwtKey, jwtRSAPublicKey string) (jwt.MapClaims, error) {
	tokenString = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(tokenString), "Bearer "))
	if tokenString == "" {
		return nil, fmt.Errorf("empty jwt token")
	}

	token, err := jwt.Parse(tokenString, func(t *jwt.Token) (interface{}, error) {
		switch t.Method.(type) {
		case *jwt.SigningMethodHMAC:
			if secret := perUserHMACKey(t.Claims); secret != "" {
				return []byte(secret), nil
			}
			if jwtKey == "" {
				return nil, fmt.Errorf("no jwt key configured")
			}
			return []byte(jwtKey), nil
		case *jwt.SigningMethodRSA:
			if jwtRSAPublicKey == "" {
				return nil, fmt.Errorf("no jwt rsa public key configured")
			}
			return jwt.ParseRSAPublicKeyFromPEM([]byte(jwtRSAPublicKey))
		default:
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
	})
	if err != nil {
		return nil, err
	}
	if !token.Valid {
		return nil, fmt.Errorf("invalid jwt token")
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil, fmt.Errorf("jwt token has no claims")
	}
	return claims, nil
}

// perUserHMACKey - the HMAC secret of the user a token claims, or "" to mean
// "use the shared key". This runs inside jwt.Parse's keyfunc, where the claims
// have been parsed but the signature is not yet trusted, so the lookup is only a
// key *selection* - a forged claim just selects a different key, and the
// signature then fails unless it matches that user's secret. That is exactly the
// property we want: whoever holds a user's secret is the only one who can mint a
// token for that user.
func perUserHMACKey(claims jwt.Claims) string {
	mapClaims, ok := claims.(jwt.MapClaims)
	if !ok {
		return ""
	}
	email := jwtClaimEmail(mapClaims)
	if email == "" {
		return ""
	}
	user := GetUser(email)
	if user == nil {
		return ""
	}
	return strings.TrimSpace(user.JWTSecret)
}

// jwtClaimEmail - the email the token names. "user"/"email"/"useremail" are the
// email claims; "sub" counts as an email when it looks like one.
func jwtClaimEmail(claims jwt.MapClaims) string {
	for _, k := range []string{"user", "email", "useremail"} {
		if v, _ := claims[k].(string); strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	if v, _ := claims["sub"].(string); v != "" {
		v = strings.TrimSpace(v)
		if strings.Contains(v, "@") {
			return v
		}
	}
	return ""
}

// IsTokenOnly - kept for callers that still ask; a JWT identity is always backed
// by a real user now, so this is only true for an anonymous identity.
func (i *Identity) IsTokenOnly() bool {
	return i != nil && i.UserID == 0
}
