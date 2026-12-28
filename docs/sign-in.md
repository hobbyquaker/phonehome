# Signing in

phonehome shows what the people of a house do online, so nobody gets to the page without signing in. There are two ways, and exactly one of them is on:

| | One password | OpenID Connect |
| --- | --- | --- |
| For | a house without an identity provider | a house that has one (authentik, Keycloak, Authelia, Pocket ID …) |
| Who | one user, one password | the accounts on a list |
| Settings | `PH_LOGIN_USER`, `PH_LOGIN_PASSWORD_FILE` | `PH_OIDC_…`, `PH_ALLOWED_ACCOUNTS`: **[oidc.md](oidc.md)** |

With neither or with both set, phonehome does not start and says so in the journal. A second factor, several accounts or resetting a password by mail are the business of a provider;
phonehome has none of them itself.

## One user, one password

There is no password from the factory and no page on which the first visitor sets one. You make it on the server; phonehome only gets its **hash** (bcrypt), from a file.

    phonehome hash-password | install -m 640 -g phonehome /dev/stdin /etc/phonehome/login-password

It asks twice and shows nothing while you type. The password needs 10 characters at least and 72 bytes at most. Then in `phonehome.env`, and no `PH_OIDC_…` and no `PH_ALLOWED_ACCOUNTS` beside it:

    PH_LOGIN_USER=me
    PH_LOGIN_PASSWORD_FILE=/etc/phonehome/login-password

With the container:

    docker compose run --rm phonehome hash-password        # prints the hash
    cat > secrets/login-password                           # paste it, Enter, Ctrl-D
    chown 65532 secrets/login-password && chmod 400 secrets/login-password

**Another password:** the same again, then restart. That ends every session, on all devices. So does another user name. **Forgotten:** the same.

## What protects it

- **Guessing:** after 5 wrong passwords from one address within 15 minutes the next ones are not even looked at, the right one neither. From all addresses together it is 100. IPv6 counts by network (`/64`).
  Somebody with very many addresses can therefore lock the door for a quarter of an hour, but not open it. If you are locked out, a restart forgets the count.
- The address comes from the last entry of the header `X-Forwarded-For`, which the reverse proxy has to set itself, as [examples/nginx.conf](../examples/nginx.conf) and Caddy do. Without it
  everybody shares one count.
- **Listening in:** the page works over HTTPS only, and the cookie of the session is only sent over it.
- **Traces:** sign-ins and failed ones are in `audit.log` in the data directory, with the time. What somebody typed as a name is not noted, because it is sometimes the password.

One password is as good as it is long, and whoever knows it can see and change everything. Take one from a password manager; the form works with them. If the page can be reached from the internet, a
provider with a second factor is the better way.

## Sessions

The same for both ways: 12 hours, in a cookie that scripts cannot read, of which the database only holds a hash. "Sign out" ends it on the server. Changing from one way to the other ends all sessions.

Everybody out at once: `sqlite3 /var/lib/phonehome/phonehome.db 'DELETE FROM sessions'`.

## When it does not work

| What you see | Meaning |
| --- | --- |
| "The name or the password is wrong." | It does not say which of the two. Upper and lower case count in the name, too |
| "Too many tries. Please try again in … minutes." | see above |
| The form comes back without a message | cookies are blocked, or the page is not opened over the address in `PH_BASE_URL` |
| Not started: `no start without a sign-in` | neither way is set |
| Not started: `two ways to sign in` | something of both is set; take one out completely |
| Not started: `… is not what phonehome hash-password prints` | the file holds the password itself, or only a part of the hash |
