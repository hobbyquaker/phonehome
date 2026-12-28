# All settings

Everything is set by environment variables, usually in a file: [phonehome.env](../examples/phonehome.env) for the server and
[phonehome-feeder.env](../examples/phonehome-feeder.env) for the feeder. Both programs check them at the start and stop with a sentence for everything that is wrong.
Variables that end in `_FILE` name a file; secrets are only ever read from files. A change needs a restart.

What is chosen **on the page** instead: how closely each kind of device is recorded, name and kind of a device, which findings send a message, and from when on
"far more than usual" counts.

## The server

**Necessary**

| Variable | Meaning |
| --- | --- |
| `PH_BASE_URL` | public address, `https://…`, without a path |
| `PH_FEED_TOKEN_FILE` | the token the feeder proves itself with, at least 32 characters |
| `PH_OIDC_ISSUER`, `PH_OIDC_CLIENT_ID`, `PH_OIDC_CLIENT_SECRET_FILE` | the sign-in: [oidc.md](oidc.md) |
| `PH_ALLOWED_ACCOUNTS` | who may sign in: `user:<name>` or `sub:<subject>`, separated by commas |

**Where**

| Variable | Default | Meaning |
| --- | --- | --- |
| `PH_LISTEN` | `127.0.0.1:8096` | only a loopback address is accepted: TLS is the job of a reverse proxy |
| `PH_DATA_DIR` | `./data`, in the container `/data` | database, `audit.log`, cache of NetBox |
| `PH_OIDC_CA_FILE` | | CA of the provider, in addition to those of the system |
| `PH_TIMEZONE` | `Europe/Berlin` | when a day begins |

**Names and kinds**

| Variable | Default | Meaning |
| --- | --- | --- |
| `PH_OPERATORS_FILE` | in the container `/data/operators.tsv.gz` | list of network operators, written by `phonehome update-operators`. Without it most destinations are unknown |
| `PH_OPERATORS_URL` | iptoasn.com | another source for it, in the same format; only for `update-operators` |
| `PH_SERVICES_FILE` | | rules of your own for services, in the format of `internal/rules/services.yml`, read before the built-in ones |
| `PH_VENDORS_DIR` | | folder with `oui.csv`, `mam.csv`, `oui36.csv` of the IEEE; Debian: `/usr/share/ieee-data` |
| `PH_MDNS` | `false` | `true`: ask the devices in the local network for name and model, every ten minutes |
| `PH_LOCAL_DNS` | `false` | `true`: ask the resolver of this machine for the names of private addresses |
| `PH_NETWORK_KINDS` | | kind by network, `iot=thing,guest=guest`; the names are those of `PHF_INTERFACES` |
| `PH_ROLE_KINDS` | | kind by role in NetBox, `Camera=camera,Switch=network` |
| `PH_NETBOX_URL`, `PH_NETBOX_TOKEN_FILE`, `PH_NETBOX_CA_FILE` | | names, roles, models and rooms from NetBox. It is only read: a token that may view devices, virtual machines, interfaces and addresses is enough |

**How much is kept**

| Variable | Default | Meaning |
| --- | --- | --- |
| `PH_HOSTS_DAYS` | `30` | days host names of things are kept, 1 to 365 |
| `PH_MAX_DB_MB` | `200` | the database never gets larger, 20 to 10000. The finest sums go first |

**Unusual traffic and messages**

| Variable | Default | Meaning |
| --- | --- | --- |
| `PH_LEARNING_DAYS` | `28` | no messages for this long after the first report, 0 to 365 |
| `PH_PUSHOVER_TOKEN_FILE`, `PH_PUSHOVER_USER_FILE` | | messages by Pushover; both or none |
| `PH_PUSHOVER_URL` | api.pushover.net | another address with the same interface |
| `PH_SMTP_ADDR` | | mail server with port, `mail.example.org:587`; switches messages by mail on |
| `PH_SMTP_TLS` | `starttls` | `starttls`, `tls` or `none`. A password is never sent with `none` |
| `PH_SMTP_USER`, `PH_SMTP_PASSWORD_FILE` | | both or none |
| `PH_SMTP_CA_FILE` | | CA of the mail server |
| `PH_MAIL_FROM`, `PH_MAIL_TO` | | one plain address each |

**Read access for a dashboard** ([dashboards.md](dashboards.md))

| Variable | Default | Meaning |
| --- | --- | --- |
| `PH_READ_TOKEN_FILE` | | switches it on; at least 32 characters, not the token of the feeder |
| `PH_READ_DEVICES` | | devices it may see one by one, `00:00:5e:00:53:01=tv` |
| `PH_READ_ALL` | `no` | `yes`: name, kind and amount of every device |

`PH_DEV=true` switches the sign-in off, for the demo and for development. It works only with a localhost address.

## The feeder

| Variable | Default | Meaning |
| --- | --- | --- |
| `PHF_SERVER` | necessary | address of the server, `https://…` |
| `PHF_TOKEN_FILE` | necessary | the same token as on the server. The systemd unit sets this itself |
| `PHF_INTERFACES` | necessary | the networks looked at, `eth0.2=media,eth0=lan:totals`. `:totals` is a limit no setting of the server can lift |
| `PHF_DNS_INTERFACES` | | interfaces on which DNS answers of the router are read: [dns-names.md](dns-names.md) |
| `PHF_LEASES` | | file with the leases of dnsmasq, for the names of the devices |
| `PHF_CA_FILE` | | CA of the server, in addition to those of the system |
| `PHF_MAX_CONNECTIONS` | `20000` | a round with more connections is left out, 100 to 262144 |
| `PHF_INTERVAL` | `60` | seconds between two rounds, 5 to 600 |
| `PHF_EVENTS` | `true` | listen for the end of connections, so that short ones count |

## Commands

| | |
| --- | --- |
| `phonehome` | the server |
| `phonehome update-operators` | fetches the list of operators as a whole |
| `phonehome licenses`, `phonehome -version` | |
| `phonehome-feeder` | the feeder |
| `phonehome-feeder -check` | one round, prints numbers without names or addresses, sends nothing |
