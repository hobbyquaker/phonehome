# Signing in with OpenID Connect

With this way phonehome leaves the sign-in to an OpenID Connect provider and then compares the account with a fixed list. If you have no provider, use
[one password](sign-in.md) instead.

**Tried with** authentik (in daily use), Keycloak 26.8, Authelia 4.39 and Pocket ID 3.5 (each in a container on 2026-12-28, behind Caddy with a private CA: sign-in,
an account that is not on the list, sign-out). Other providers should work if they can do what follows; nobody has tried them.

- [What the provider has to do](#what-the-provider-has-to-do) · [Settings of phonehome](#settings-of-phonehome) · [Who may sign in](#who-may-sign-in)
- [authentik](#authentik) · [Keycloak](#keycloak) · [Authelia](#authelia) · [Pocket ID](#pocket-id)
- [A certificate authority of your own](#a-certificate-authority-of-your-own) · [Sessions and signing out](#sessions-and-signing-out) · [When it does not work](#when-it-does-not-work)

## What the provider has to do

| | |
| --- | --- |
| Flow | Authorization Code, with PKCE (`S256`, always sent) |
| Client | confidential, with a secret. Sent as HTTP Basic, or in the form if the provider refuses that |
| Redirect URI | `https://phonehome.example.org/auth/callback`, exactly: `PH_BASE_URL` plus `/auth/callback` |
| Scopes | `openid profile` |
| Signature of the ID token | with a key (such as RS256 or ES256). HS256, signed with the client secret, is refused |
| Claims | `sub`; `preferred_username` for entries like `user:me`, from the ID token or the userinfo endpoint; `name` for display |
| Discovery | `<issuer>/.well-known/openid-configuration`, reachable **from the server** of phonehome, not only from your browser |

Groups, roles and refresh tokens are not used. No token of the provider is stored.

## Settings of phonehome

    PH_BASE_URL=https://phonehome.example.org
    PH_OIDC_ISSUER=https://auth.example.org/application/o/phonehome/
    PH_OIDC_CLIENT_ID=phonehome
    PH_OIDC_CLIENT_SECRET_FILE=/etc/phonehome/oidc-client-secret
    PH_ALLOWED_ACCOUNTS=user:me,user:partner

The issuer has to be written **exactly** as the provider writes it, with or without the slash at the end. This shows it:

    curl -s https://auth.example.org/application/o/phonehome/.well-known/openid-configuration | grep -o '"issuer": *"[^"]*"'

The secret goes into a file, not into the settings. This reads it from the keyboard, so that it does not end up in the history of the shell
(paste it, Enter, Ctrl-D):

    install -m 640 -g phonehome /dev/stdin /etc/phonehome/oidc-client-secret

With the container it is `secrets/oidc-client-secret`, readable for the user 65532.

## Who may sign in

Two locks, and both have to open:

1. **The provider:** allow the application only to the people who may see what the house sends, by group or binding.
2. **`PH_ALLOWED_ACCOUNTS`:** every account by name. There are no groups here on purpose: a wrong click at the provider does not open the page.

An entry is `user:<preferred_username>` or `sub:<subject>`. The subject never changes and is the safer choice **if people can change their own user name at your
provider**: then somebody could take a name from the list. To learn it, let the person try once. The journal names the account in both forms:

    sign-in failed reason=not_allowed err="account not in PH_ALLOWED_ACCOUNTS: sub:58eece5f-… user:bob"

Everybody who may sign in sees everything and may change everything, including deleting. There are no roles.
A change of the list needs a restart; it then also ends the sessions of accounts that are no longer on it.

## authentik

*Applications → Applications → New Application*, provider type **OAuth2/OIDC**:

| Setting | Value |
| --- | --- |
| Slug | `phonehome`; it becomes part of the issuer |
| Client type | Confidential |
| Grant types | **Authorization Code** has to be among them. We have seen a provider with an empty list, and the error does not say why |
| Redirect URI (strict) | `https://phonehome.example.org/auth/callback` |
| **Signing key** | choose one, such as the self-signed certificate that comes with authentik. Without it the tokens are signed with the client secret, and phonehome refuses them |
| Scopes | `openid` and `profile` are enough |
| Bindings (of the application) | the group or the people who may see the page |

Issuer: `https://auth.example.org/application/o/phonehome/`, **with** the slash at the end.

## Keycloak

In your realm, not in `master`: *Clients → Create client*.

| Setting | Value |
| --- | --- |
| Client type, Client ID | OpenID Connect, `phonehome` |
| Client authentication | On (this makes it confidential) |
| Authentication flow | only **Standard flow** |
| Valid redirect URIs | `https://phonehome.example.org/auth/callback` |
| PKCE method | `S256`, optional |

The secret is on the tab *Credentials*. Issuer: `https://keycloak.example.org/realms/<realm>`, **without** a slash at the end. User names in Keycloak are lower case:
`user:me`, not `user:Me`. By default every account of the realm may use a client; here `PH_ALLOWED_ACCOUNTS` is what keeps the others out.

## Authelia

Authelia needs its OpenID Connect provider switched on (`hmac_secret` and a key in `jwks`, see its documentation). Then a client:

```yaml
identity_providers:
  oidc:
    clients:
      - client_id: phonehome
        client_name: phonehome
        client_secret: '$pbkdf2-sha512$…'      # the hash, not the secret
        authorization_policy: two_factor
        redirect_uris: ['https://phonehome.example.org/auth/callback']
        scopes: [openid, profile]
```

    authelia crypto hash generate pbkdf2 --variant sha512 --random --random.length 64 --random.charset rfc3986

prints a new secret (it goes into the file of phonehome) and its hash (it goes here). Issuer: `https://auth.example.org`, without a slash. Authelia keeps the user name out of
the ID token; phonehome then asks the userinfo endpoint, so no `claims_policy` is necessary.

## Pocket ID

Small, with passkeys instead of passwords. *Administration → Clients → Add client*:

| Setting | Value |
| --- | --- |
| Client type | Confidential |
| Callback URL | `https://phonehome.example.org/auth/callback` |
| *Access* → Who can sign in | the groups that may see the page. **A new client lets nobody in** |

Client ID and secret are shown after creating it. Issuer: the address of Pocket ID, such as `https://id.example.org`, without a slash.

## A certificate authority of your own

If the provider has a certificate of a private CA, phonehome has to know it. Either install it in the system (`/usr/local/share/ca-certificates/`, then
`update-ca-certificates`) or name the file; it counts in addition to those of the system:

    PH_OIDC_CA_FILE=/etc/phonehome/ca.pem

In the container only the second way works: put the file into `secrets/`. It has to be the root certificate as PEM, not that of the provider.
NetBox and mail have settings of their own (`PH_NETBOX_CA_FILE`, `PH_SMTP_CA_FILE`), the feeder `PHF_CA_FILE`.

## Sessions and signing out

- A sign-in lasts **12 hours**, then the provider is asked again. This cannot be changed. The cookie is `__Host-ph_session`: only for this host, only over
  HTTPS, not readable for scripts. The database holds only its hash.
- **Signing out ends the session of phonehome, not that of the provider.** If you are still signed in there, the next click on "Sign in" lets you in without a question.
- Somebody whose account is locked at the provider keeps the session for up to 12 hours. Faster: take the account off `PH_ALLOWED_ACCOUNTS` and restart.
- Everybody out: `sqlite3 /var/lib/phonehome/phonehome.db 'DELETE FROM sessions'`.
- If the provider is away nobody can sign in, but open sessions and the counting go on.
- Every sign-in, and every one that failed because of the list, is in `audit.log` in the data directory.

## When it does not work

The page only says roughly what happened. The reason is in the journal: `journalctl -u phonehome | grep sign-in`, or `docker compose logs phonehome`.

| On the page | In the journal | What to do |
| --- | --- | --- |
| The sign-in service does not answer | `did not match the issuer URL returned by provider` | write `PH_OIDC_ISSUER` as the provider does; usually the slash at the end |
| | `certificate signed by unknown authority` | [`PH_OIDC_CA_FILE`](#a-certificate-authority-of-your-own) |
| | `404 Not Found` | wrong slug or realm in the issuer |
| | `no such host`, `connection refused` | the server of phonehome cannot reach the provider, even if your browser can |
| The sign-in could not be checked | `code exchange: … Invalid client credentials` (`invalid_client` with others) | wrong client secret, or the hash instead of the secret |
| | `id token: … expired` or `before the nbf` | the clocks of the two machines differ |
| The sign-in service has no signing key set … | `signs with a shared secret, select a signing key` | choose a signing key at the provider |
| The sign-in service has refused the sign-in | what the provider says about it | grant type, scopes, or the person may not use the application |
| This account is not allowed here | `account not in PH_ALLOWED_ACCOUNTS: sub:… user:…` | add one of the two forms, restart |
| The sign-in has expired … | `reason=state` | more than ten minutes on the page of the provider, or cookies are blocked. Try again |

**The provider itself shows an error** about the redirect URI: it is not exactly `PH_BASE_URL` plus `/auth/callback`.
**"This name does not belong to this service (PH_BASE_URL)"** (status 421): the reverse proxy does not pass on the name; `proxy_set_header Host $host`.

phonehome does not start at all, and says so in the journal:

| Message | Meaning |
| --- | --- |
| `no start without a sign-in: …` | nothing of it is set |
| `PH_OIDC_…: …` | one of the three settings is missing |
| `two ways to sign in are set: …` | `PH_LOGIN_…` is set, too: [sign-in.md](sign-in.md) |
| `PH_ALLOWED_ACCOUNTS: "alice" must look like sub:<subject> or user:<username>` | write `user:alice` |
| `PH_OIDC_CLIENT_SECRET_FILE: open …: no such file or directory` (or `permission denied`) | path, or rights of the file |
| `PH_BASE_URL: must be https` | the sign-in only works behind TLS |
