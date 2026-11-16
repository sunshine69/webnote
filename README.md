## Quick build

forget about these build script using quirky docker compose build :). If you run ubuntu or any other linux
distro you can run

```
go build -trimpath --tags "json1 fts5 secure_delete osusergo netgo sqlite_stat4 sqlite_foreign_keys" -ldflags="-X main.version=v1.0 -extldflags=-static -w -s"
```

and the binary will be produced `webnote-go`.

Run `./webnote-go -h` for quick help to setup.

If you copy the binary to other location make sure you copy the directory `asset` as well.

Tests:

```
go test ./models -run TestIdentity   # JWT -> identity mapping and the permissions around it
go test ./...                        # app and models packages
```

## Changing the admin password

The default login after `-setup` is `admin@admin.com` / `1qa2ws`. To change it, log
in, open `/edituser`, put the current password in **Password** (the confirmation
field) and the replacement in the new-password field, then click **Add/Edit User**.
Log out and back in with the new password.

If you changed the password on a build from before this fix, the login may have
stopped working: the password change hashed the new password with an empty salt
while writing the configured salt length into the user row, so the next login
sliced a salt out of a hash that had none. Such rows are repaired automatically on
the next successful login - the salt length is derived from the hash itself, which
is what has to agree with it - and re-hashed with the configured salt, so the
second login needs no repair. Accounts are only ever repaired when the password
supplied is correct; a row that already verifies at its own salt length is left
untouched.

As a last resort, if you cannot remember the password at all, reset it from an
interactive terminal:

```
./webnote-go -db webnote.db -cmd set_admin_password
```

Run it at a prompt, not piped or scripted: the password is read through
`terminal.ReadPassword`, which needs a real terminal. Piping it in is refused with
an error and leaves the password unchanged.

`reset-user-password.sh` does the same thing straight against the sqlite file, for
any user (`-email`) when you cannot run the binary at all. It builds the hash the
login expects - `base64(sha512(password || salt) || salt)` with a `salt_length`
byte random salt - and writes the hash and that length together, since either one
alone makes the row unverifiable. Also type it at a prompt; piping is refused.

## Upgrading an older database

Schema changes are not applied automatically to an existing database, so after
upgrading an old install the app can fail with `no such column: jwt_secret` or
`no such table: ...`. Add what is missing with:

```
./webnote-go -db webnote.db -cmd db_migrate
```

It creates the missing tables and columns and changes no rows, so it is safe to
run more than once (the second run reports that the schema is already current).
Unlike the other commands, it refuses a `-db` path that does not exist instead
of setting a new database up there, because migrating an empty file would look
like a success. In `DB_STORAGE_ON_CIFS` mode it also refuses, because setup
there builds a new file and copies it over the database. Run this before
`-cmd set_admin_password` if both are needed.

The database is whichever file `-db` names. If `-db` is left out, the `DBPATH`
environment variable is used instead, which is how the docker images point the
app at their volume. When both are present `-db` wins, and a command run with
neither is an error rather than a silent run against an empty database.

## JWT authentication

Every route accepts an `Authorization: Bearer <jwt>` token instead of a login session. The token is
validated with the HMAC secret in env `API_KEY` (the same key `webnote` prints at startup), or with
an RSA public key in env `JWT_RSA_PUBLIC_KEY` / config key `jwt_rsa_public_key` when you want RS256.

The payload must name a real user, otherwise the request is rejected with 401. Accepted claim names
are `user`, `email`, `useremail`, or an email in `sub`. `exp`/`iat` are checked when present.

```
curl -H "Authorization: Bearer $TOKEN" 'http://localhost:8080/search?keyword=recipe'
curl -H "Authorization: Bearer $TOKEN" -X POST --data-urlencode 'title=note' --data-urlencode 'content=text' 'http://localhost:8080/savenote?t=2'
curl -H "Authorization: Bearer $TOKEN" 'http://localhost:8080/view?id=1'
```

A token runs as the user it names: the user row supplies the id and the groups, so search only
returns that user's groups, and add/edit/delete follow the note permission like a login session
would. A token the server cannot validate (bad signature, expired, unknown user) is answered with
401 - it never rides along with a browser session that happens to be logged in. Build a token with
the jwt tool page at `/assets/media/html/jwt-tool.html` (HS256, paste the `JWT_KEY` the server
prints at startup as the secret).

The `/proxy` endpoints are the exception: they only check that the token is signed by this server
(and not expired) and do not require it to name a webnote user, because the upstream service decides
what to do with the request. Every other route requires a real user as described above.

### Per user JWT secret

`API_KEY` is the shared secret, but a user can have their own. Set it on the `/edituser` page (the
"JWT secret for this user" row - paste one, or let *Generate JWT Secret* make one; it is shown once).
It lives in the `user.jwt_secret` column, which is added automatically to a database created by an
older release.

Once a user has a secret of their own, their tokens are validated **only** against that secret - the
shared `API_KEY` no longer authenticates that user, so another user's secret cannot forge their
tokens and a leaked shared key does not grant them access. A user with an empty `jwt_secret` keeps
using `API_KEY`, so nothing changes for setups that do not use this. Clearing the secret returns the
user to the shared key.

Per user secrets apply to HS256 only. RS256 has no per user key - the server only holds the public
key, so every RS256 token is verified against `jwt_rsa_public_key`.

Mind the ordering when you switch a user over: setting a user's secret while authenticating as that
same user with an `API_KEY` token locks that token out on the spot - re-issue it with the new secret.
An admin holding a shared-key token can set other users' secrets without affecting their own access,
and a browser logged in with a session cookie is never affected.

The secret is stored in plain text because HMAC needs the actual shared secret to verify a
signature; it cannot be hashed the way a login password is. Treat the database like a key store.

```
# token for one user, signed with that user's own secret - nobody else's key works
curl -H "Authorization: Bearer $TOKEN_FOR_THIS_USER" 'http://localhost:8080/view?id=1'
```

## Apps

To see webnote apps in the folder `app` and in main route in `main.go`. To create new app just add new file in `app` and route in `main.go`. The GUI can be html file in `assets/media/html`. See an example of a onetime password share link app in [here](https://gonote.duckdns.org:6919/assets/media/html/onetime-secret.html)

If the new app needs to save data into the database you can use the table `note` and store the content as a json string. Then use the sqlite json extention in your app to select/update/query.

## Docker image to run on azure webapp

Run latest image: `docker run --rm -p 8080:8080 -v $(pwd):/home stevekieu/webnote-azure-app:v1.12`. Then access http://localhost:8080

The image is built using command
`docker build -t stevekieu/webnote-azure-app:v1.12 --build-arg APP_VERSION=v1.12 -f Dockerfile.azure-app-svc .`

You can build yourself tag different image and play around.
