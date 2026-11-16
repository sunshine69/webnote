#!/usr/bin/env bash
# reset-user-password.sh - set a user's password directly in the sqlite database,
# producing exactly the hash webnote's login expects (u.ComputeHash):
#
#   salt      = rand(salt_length) raw bytes              (utils.MakeSalt)
#   passwd    = base64( sha512(password || salt) || salt )   (utils.ComputeHash)
#
# salt_length is the number of RAW salt bytes, and the salt is appended to the
# digest in raw form, so the column must be written together with the hash:
# login slices the last salt_length bytes off the decoded hash.
#
# Usage:  ./reset-user-password.sh [-db FILE] [-email ADDR] [-salt N]
#         password is prompted on the terminal (never on the command line, so it
#         does not land in your shell history).
set -euo pipefail

DB="webnote.db"
EMAIL="admin@admin.com"
SALT=""

while [ $# -gt 0 ]; do
	case "$1" in
		-db)    DB="$2"; shift 2 ;;
		-email) EMAIL="$2"; shift 2 ;;
		-salt)  SALT="$2"; shift 2 ;;
		*)      echo "unknown argument: $1" >&2; exit 1 ;;
	esac
done

[ -f "$DB" ] || { echo "database not found: $DB" >&2; exit 1; }

sqlite3 "$DB" "select email from user where email='$EMAIL';" | grep -q . || {
	echo "no such user: $EMAIL" >&2
	echo "existing users:" >&2
	sqlite3 "$DB" "select email, salt_length from user;" >&2
	exit 1
}

# A row whose salt_length is 0 or larger than its own hash cannot verify, so fall
# back to the length webnote hashes with by default (config salt_length = 12).
if [ -z "$SALT" ]; then
	SALT=$(sqlite3 "$DB" "select case when salt_length between 1 and 127 then salt_length else 12 end from user where email='$EMAIL';")
fi
if [ "$SALT" -lt 1 ] || [ "$SALT" -gt 127 ]; then
	echo "salt_length out of range: $SALT" >&2
	exit 1
fi

# Same reason as webnote's own prompt: a piped password would be read as empty,
# and an empty password is worse than no change at all.
[ -t 0 ] || { echo "password must be typed at a prompt, not piped" >&2; exit 1; }

# Staged before the prompt so one trap covers both the temp files and echo: an
# interrupted read must not leave the terminal muted.
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"; stty echo 2>/dev/null || true' EXIT

printf 'New password for %s: ' "$EMAIL"
stty -echo
NEWPW=$(cat)
stty echo
printf '\n'
[ -n "$NEWPW" ] || { echo "empty password - nothing changed" >&2; exit 1; }

# raw salt bytes: utils.MakeSalt(salt_length) returns that many crypto random bytes
printf '%s' "$NEWPW" > "$TMP/pw"
openssl rand "$SALT" > "$TMP/salt"
# base64 MUST be unwrapped (-w 0): wrapped output inserts newlines that make the
# stored hash undecodable, so VerifyPassword would reject any password.
HASH=$( { cat "$TMP/pw" "$TMP/salt" | openssl dgst -sha512 -binary; cat "$TMP/salt"; } | base64 -w 0 )

# single quotes in the address would break the statement; SQL escapes them by doubling.
EMAIL_SQL=${EMAIL//\'/\'\'}
sqlite3 "$DB" "update user set passwd='$HASH', salt_length=$SALT, attempt_count=0, last_attempt=0 where email='$EMAIL_SQL';"
echo "password set for $EMAIL (salt_length $SALT)"
