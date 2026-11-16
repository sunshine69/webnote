package models

import (
	"encoding/base64"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/jbrodriguez/mlog"
	"github.com/pquerna/otp/totp"
	u "github.com/sunshine69/golang-tools/utils"
)

type User struct {
	ID         int64
	GroupNames string //coma sep group names
	Groups     []*Group
	// DisplayName - what the templates show as "Hi <user>". For a real user it
	// is the email; for a JWT authenticated request it is the token's subject or
	// email plus the auth method (see models.IdentityFromJWT).
	DisplayName string
	// AuthMethod - "session" or "jwt". Empty means not authenticated.
	AuthMethod   string
	FirstName    string
	LastName     string
	Email        string
	Address      string
	PasswordHash string
	SaltLength   int8
	HomePhone    string
	WorkPhone    string
	MobilePhone  string
	ExtraInfo    string
	LastAttempt  int64
	AttemptCount int8
	LastLogin    int64
	PrefID       int8
	TotpPassword string
	// JWTSecret - optional per-user HMAC secret. When set, a JWT naming this user
	// is validated against THIS secret instead of the shared API_KEY, so one
	// user's secret cannot mint another user's token. Empty means "fall back to
	// the global key". json:"-" keeps it out of the user search JSON. It is stored
	// in plain text because HMAC verification needs the secret itself - it cannot
	// be hashed the way a login password is.
	JWTSecret string `json:"-"`
}

// update - Only be called from the GetUserXXX which complete the user object with external objects, references etc.
func (u *User) update() {
	if u.GroupNames != "" {
		for _, group := range strings.Split(u.GroupNames, ",") {
			if group == "" {
				continue
			}
			group = strings.TrimSpace(group)
			mlog.Info("add user %v to group %s\n", u, group)
			u.SetGroup(group)
		}
	}
	DB := GetDB("")
	defer DB.Close()
	rows, e := DB.Query(`SELECT
		g.id,
		g.name,
		g.description
	FROM user_group AS ug, ngroup AS g
	WHERE ug.group_id = g.id
	AND ug.user_id = $1`, u.ID)
	if e != nil {
		log.Fatalf("ERROR %v\n", e)
	}
	defer rows.Close()
	var gNames []string
	for rows.Next() {
		gr := Group{}
		if e := rows.Scan(&gr.ID, &gr.Name, &gr.Description); e != nil {
			log.Fatalf("ERROR user update. Can not query group - %v\n", e)
		}
		u.Groups = append(u.Groups, &gr)
		gNames = append(gNames, gr.Name)
	}
	u.GroupNames = strings.Join(gNames, `,`)
}

// SetGroup -
func (u *User) SetGroup(gnames ...string) {
	DB := GetDB("")
	defer DB.Close()
	userID := u.ID
	for _, gname := range gnames {
		g := GetGroup(gname)
		if g != nil {
			if e := DB.QueryRow(`SELECT group_id FROM user_group WHERE user_id = $1 AND group_id = $2`, userID, g.ID).Scan(&g.ID); e != nil {
				mlog.Error(fmt.Errorf(" %v", e))
				mlog.Info("SetGroup can not get the group. Going to insert new one - %v\n", e)
				tx, _ := DB.Begin()
				res, e := tx.Exec(`INSERT INTO user_group(user_id, group_id) VALUES($1, $2)`, userID, g.ID)
				if e != nil {
					tx.Rollback()
					log.Fatalf("ERROR SetGroup can not set group to user - %v\n", e)
				}
				tx.Commit()
				id, _ := res.LastInsertId()
				mlog.Info("Insert one row to user_group - ID %d - , user ID %d\n", id, userID)
			}
		}
	}
}

// UserNew - It will Call Save
func UserNew(u User) *User {
	u.Save()
	return &u
}

// Save a User. If new User then create on. If existing User then update.
func (n *User) Save() {
	currentUser := GetUser(n.Email)
	DB := GetDB("")
	defer DB.Close()
	var sql string

	tx, _ := DB.Begin()
	if currentUser == nil {
		mlog.Info("New User %s\n", n.Email)
		sql = `INSERT INTO user(
			f_name,
			l_name,
			email,
			address,
			h_phone,
			w_phone,
			m_phone,
			extra_info,
			last_attempt,
			attempt_count,
			last_login,
			pref_id,
			salt_length,
			passwd,
			totp_passwd,
			jwt_secret) VALUES($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16);`
		res, e := tx.Exec(sql, n.FirstName, n.LastName, n.Email, n.Address, n.HomePhone, n.WorkPhone, n.MobilePhone, n.ExtraInfo, n.LastAttempt, n.AttemptCount, n.LastLogin, n.PrefID, n.SaltLength, n.PasswordHash, n.TotpPassword, n.JWTSecret)
		//There seems to be a race condition/bug in sqlite3 driver when dealing with type. If we set passwd not null default "", somehow at a stage golang sqlite see the next fields 'salt_length' after is of type text rather than integer and when scanning causing error.
		//We have to insert it in the passwd and all other empty string to avoid null.
		if e != nil {
			tx.Rollback()
			log.Fatalf("ERROR can not insert user - %v\n", e)
		}
		n.ID, _ = res.LastInsertId()
	} else {
		mlog.Info("Update the User %s\n", n.Email)
		sql = `UPDATE user SET
			f_name = $1,
			l_name = $2,
			address = $3,
			h_phone = $4,
			w_phone = $5,
			m_phone = $6,
			extra_info = $7,
			last_attempt = $8,
			attempt_count  = $9,
			last_login = $10,
			pref_id = $11,
			salt_length = $12
			WHERE email = $13`
		_, e := tx.Exec(sql,
			u.Ternary(n.FirstName != currentUser.FirstName, n.FirstName, currentUser.FirstName),
			u.Ternary(n.LastName != currentUser.LastName, n.LastName, currentUser.LastName),
			u.Ternary(n.Address != currentUser.Address, n.Address, currentUser.Address),
			u.Ternary(n.HomePhone != currentUser.HomePhone, n.HomePhone, currentUser.HomePhone),
			u.Ternary(n.WorkPhone != currentUser.WorkPhone, n.WorkPhone, currentUser.WorkPhone),
			u.Ternary(n.MobilePhone != currentUser.MobilePhone, n.MobilePhone, currentUser.MobilePhone),
			u.Ternary(n.ExtraInfo != currentUser.ExtraInfo, n.ExtraInfo, currentUser.ExtraInfo),
			u.Ternary(n.LastAttempt != currentUser.LastAttempt, n.LastAttempt, currentUser.LastAttempt),
			u.Ternary(n.AttemptCount == 1, n.AttemptCount, currentUser.AttemptCount),
			u.Ternary(n.LastLogin != currentUser.LastLogin, n.LastLogin, currentUser.LastLogin),
			u.Ternary(n.PrefID != currentUser.PrefID, n.PrefID, currentUser.PrefID),
			u.Ternary(n.SaltLength != 0, n.SaltLength, currentUser.SaltLength),
			n.Email)
		if e != nil {
			tx.Rollback()
			log.Fatalf("ERROR can not update user %v\n", e)
		}
		n.ID = currentUser.ID
	}
	tx.Commit()
	//Refresh user object from udpated db
	n.update()
}

// GetUserByID - always return an up-to-date user object in full, it will call .update() to update data not directly from database
func GetUserByID(id int64) *User {
	DB := GetDB("")
	defer DB.Close()
	u := &User{ID: id}
	if e := DB.QueryRow(`SELECT
		id,
		f_name,
		l_name,
		email,
		address,
		passwd,
		salt_length,
		totp_passwd,
		h_phone,
		w_phone,
		m_phone,
		extra_info,
		last_attempt,
		attempt_count,
		last_login,
		pref_id,
		COALESCE(jwt_secret, '') AS jwt_secret
		FROM user WHERE id = $1`, id).Scan(&u.ID, &u.FirstName, &u.LastName, &u.Email, &u.Address, &u.PasswordHash, &u.SaltLength, &u.TotpPassword, &u.HomePhone, &u.WorkPhone, &u.MobilePhone, &u.ExtraInfo, &u.LastAttempt, &u.AttemptCount, &u.LastLogin, &u.PrefID, &u.JWTSecret); e != nil {
		mlog.Info("- Can not find user ID '%d' - %v\n", id, e)
		return nil
	}
	u.update()
	return u
}

// GetUser - by email always return an up-to-date user object in full, it will call .update() to update data not directly from database
func GetUser(email string) *User {
	DB := GetDB("")
	defer DB.Close()
	u := &User{Email: email}
	if e := DB.QueryRow(`SELECT
		id,
		f_name,
		l_name,
		email,
		address,
		passwd,
		salt_length,
		totp_passwd,
		h_phone,
		w_phone,
		m_phone,
		extra_info,
		last_attempt,
		attempt_count,
		last_login,
		pref_id,
		COALESCE(jwt_secret, '') AS jwt_secret
		FROM user WHERE email = $1`, email).Scan(&u.ID, &u.FirstName, &u.LastName, &u.Email, &u.Address, &u.PasswordHash, &u.SaltLength, &u.TotpPassword, &u.HomePhone, &u.WorkPhone, &u.MobilePhone, &u.ExtraInfo, &u.LastAttempt, &u.AttemptCount, &u.LastLogin, &u.PrefID, &u.JWTSecret); e != nil {
		mlog.Info("- Can not find user email '%s' - %v\n", email, e)
		return nil
	}
	u.update()
	return u
}

func (n *User) String() string {
	if n.FirstName != "" || n.LastName != "" {
		return n.FirstName + " " + n.LastName
	} else {
		return n.Email
	}
}

// VerifyLogin -
func VerifyLogin(username, password, otp, userIP string) (*User, error) {
	user := GetUser(username)

	if user != nil {
		user.LastAttempt = time.Now().UnixNano()
		if user.AttemptCount > 3 {
			user.Save()
			return nil, fmt.Errorf("max attempts reached")
		}
		user.AttemptCount = user.AttemptCount + 1
		if !user.VerifyPassword(password) {
			user.Save()
			return nil, fmt.Errorf("fail Password")
		}
		if user.LastLogin == 0 {
			user.LastLogin = time.Now().UnixNano()
			user.AttemptCount = 0
			user.ExtraInfo = user.ExtraInfo + " First Time Login "
			user.Save()
			return user, nil
		}

		whitelistIP := GetConfigSave("white_list_ips", "")
		if !CheckUserIPInWhiteList(userIP, whitelistIP) {
			if !totp.Validate(otp, user.TotpPassword) {
				user.Save()
				return nil, fmt.Errorf("fail OTP")
			}
		}
	} else {
		return nil, fmt.Errorf("User does not exist")
	}
	if user != nil {
		user.AttemptCount = 0
		user.LastLogin = time.Now().UnixNano()
		user.Save()
	}
	return user, nil
}

// configuredSaltLength - the salt length to hash with when a caller hands us a
// user that has none, and the length a repaired row is rewritten with. Reading
// it from config keeps this and any operator expectation in the same place; the
// value actually used is always written back to the row by SetUserPassword, so
// verification can depend on the row rather than on config staying put.
func configuredSaltLength() int8 {
	// GetConfig rather than GetConfigSave: hashing must not depend on being able
	// to write the config row back, which fails during the first setup run when
	// the appconfig table does not exist yet.
	saltLength, _ := strconv.Atoi(GetConfig("salt_length", "12"))
	if saltLength <= 0 || saltLength > 127 {
		return 12
	}
	return int8(saltLength)
}

// saltLengthFromHash - recover the salt length a stored hash was built with.
// ComputeHash appends the raw salt after the 64 byte SHA-512 digest, so
// whatever remains of the decoded hash is the salt. Callers that only have
// salt_length = 0 to go by (rows written before the length was carried through
// every write path) can ask the hash itself instead of guessing.
// The second return reports whether the length could be derived at all, which
// matters because a length of zero is itself a legitimate answer - rows hashed
// before the length was persisted really do carry no salt.
func saltLengthFromHash(passwordHash string) (int, bool) {
	decoded, e := base64.StdEncoding.DecodeString(passwordHash)
	if e != nil || len(decoded) < 64 {
		return 0, false
	}
	return len(decoded) - 64, true
}

// VerifyPassword - check a password against a stored hash, tolerating rows
// whose recorded salt_length does not match the hash.
//
// The salt is appended after the 64 byte digest, so the length it was built
// with is always recoverable from the hash itself, and that is the only value
// that can verify. Rows disagreeing with their own hash exist for two reasons:
// the edit user page used to hash with an empty salt while VerifyLogin then
// substituted the configured length, and that failed login saved the guessed
// length back to the row - turning a recoverable salt_length of 0 into an
// unrecoverable 12. So derive from the hash, and only fall back to the stored
// value when the hash is too short to read a salt out of.
//
// When the two disagree the row is repaired, because leaving it wrong means
// every later verification has to derive it again.
func (user *User) VerifyPassword(password string) bool {
	decoded, e := base64.StdEncoding.DecodeString(user.PasswordHash)
	if e != nil {
		return false
	}
	stored := int(user.SaltLength)
	// VerifyHash slices off the last saltLength bytes, so a stored length
	// bigger than the hash would panic rather than just fail.
	if stored < 0 || stored > len(decoded) {
		stored = 0
	}
	// Try what the row says first, then what the hash says. Both are needed: a
	// row can be wrong in either direction, and only one of them can verify.
	candidates := []int{stored}
	if derived, readable := saltLengthFromHash(user.PasswordHash); readable && derived != stored {
		candidates = append(candidates, derived)
	}
	for _, l := range candidates {
		if !u.VerifyHash(password, user.PasswordHash, l) {
			continue
		}
		// The password is right and the plaintext is in hand, so repair the row
		// where it actually needs it: either the column did not verify (it
		// disagreed with its own hash, so leaving it would mean deriving again on
		// every login), or the hash carries no salt at all. A row that verified at
		// its own salt length is healthy and left exactly as it is, even if that
		// length is not the configured one.
		if l != stored || (l == 0 && configuredSaltLength() != 0) {
			user.SaltLength = configuredSaltLength()
			user.SetUserPassword(password)
		}
		return true
	}
	return false
}

func (user *User) SetUserPassword(p string) {
	user.Save()
	// A zero here means the caller built a bare User{} from form values, and
	// MakeSalt(0) returns an empty salt: the hash would then be unverifiable
	// for anyone who reads salt_length back as 12. Pick the configured length
	// and persist it below so hash and stored length always agree.
	if user.SaltLength == 0 {
		user.SaltLength = configuredSaltLength()
	}
	salt := u.MakeSalt(user.SaltLength)
	PasswordHash := u.ComputeHash(p, *salt)
	DB := GetDB("")
	defer DB.Close()
	tx, _ := DB.Begin()
	sql := `UPDATE user SET
			passwd = $1,
			salt_length = $2
			WHERE email = $3`
	_, e := tx.Exec(sql, PasswordHash, user.SaltLength, user.Email)
	if e != nil {
		tx.Rollback()
		log.Fatalf("ERROR SetUserPassword can not update user %v\n", e)
	}
	tx.Commit()
	user.PasswordHash = PasswordHash
}

// SetJWTSecret - store a per-user HMAC secret used to validate JWT tokens that
// name this user. An empty secret clears it and the user falls back to the
// shared API_KEY. It is stored in plain text (HMAC verification needs the secret
// itself, unlike a login password which is hashed).
func (user *User) SetJWTSecret(secret string) {
	DB := GetDB("")
	defer DB.Close()
	tx, _ := DB.Begin()
	sql := `UPDATE user SET jwt_secret = $1 WHERE email = $2`
	if _, e := tx.Exec(sql, secret, user.Email); e != nil {
		tx.Rollback()
		mlog.Warning("SetJWTSecret can not update user %v\n", e)
		return
	}
	tx.Commit()
	user.JWTSecret = secret
}

// GenerateJWTSecret - mint a fresh random secret, save it, and return it so it
// can be shown to the user once.
func (user *User) GenerateJWTSecret() string {
	secret := u.GenRandomString(34)
	user.SetJWTSecret(secret)
	return secret
}

func (u *User) SaveUserOTP() {
	DB := GetDB("")
	defer DB.Close()
	tx, _ := DB.Begin()
	sql := `UPDATE user SET
			totp_passwd = $1
			WHERE email = $2`
	_, e := tx.Exec(sql, u.TotpPassword, u.Email)
	if e != nil {
		tx.Rollback()
		log.Fatalf("ERROR SaveUserOTP can not update user %v\n", e)
	}
	tx.Commit()
}

func SearchUser(kw string) []*User {
	DB := GetDB("")
	defer DB.Close()
	q := fmt.Sprintf(`SELECT
		id,
		f_name,
		l_name,
		email,
		address,
		passwd,
		salt_length,
		totp_passwd,
		h_phone,
		w_phone,
		m_phone,
		extra_info,
		last_attempt,
		attempt_count,
		last_login,
		pref_id,
		COALESCE(jwt_secret, '') AS jwt_secret
		FROM user WHERE email like "%%%s%%"`, kw)
	res, e := DB.Query(q)
	if e != nil {
		log.Fatalf("ERROR SearchUser query - %v\n", e)
	}
	o := []*User{}
	for res.Next() {
		n := &User{}
		res.Scan(&n.ID, &n.FirstName, &n.LastName, &n.Email, &n.Address, &n.PasswordHash, &n.SaltLength, &n.TotpPassword, &n.HomePhone, &n.WorkPhone, &n.MobilePhone, &n.ExtraInfo, &n.LastAttempt, &n.AttemptCount, &n.LastLogin, &n.PrefID, &n.JWTSecret)

		n.update()
		o = append(o, n)

	}
	return o
}
