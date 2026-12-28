# Changelog

All notable changes to phonehome. Versions follow [semantic versioning](https://semver.org/); before 1.0 a new minor version may
change settings, and says so here. The database is migrated automatically when a newer program starts.

## 0.3.0 (2026-12-28)

- **Tokens for dashboards on the page:** under Settings, each with a name, what it may see (the sums of the house, or single devices too) and when it was used last. A token is shown once and stored only as a hash.
  Creating and deleting work at once, without a restart ([docs/dashboards.md](docs/dashboards.md)). The token in `PH_READ_TOKEN_FILE` goes on working beside them, with `PH_READ_ALL` and `PH_READ_DEVICES`, which count only for it.
  The answers have not changed.

**Updating from 0.2.0:** replace the program and restart. No setting has to change. After going back to 0.2.0, tokens made on the page do not work.

## 0.2.0 (2026-12-28)

- **Sign-in without a provider:** one user with one password, set on the server by `phonehome hash-password`. Wrong passwords are limited by address. It is the alternative to OpenID Connect, not an
  addition: exactly one of the two is on ([docs/sign-in.md](docs/sign-in.md)). Installations with OpenID Connect need no change.
- **NetBox on the page:** address, token and CA under Settings, with "Test connection" and a switch to turn it off, and which role is which category. What is set by variables (`PH_NETBOX_…`, `PH_ROLE_KINDS`)
  goes on working and wins; the page then only shows it. A token entered on the page is in the database and therefore in its backups.
- **English and German:** the page is in English, or in German in a browser set to German, and can be switched under Settings. Messages, and names for dashboards, have a language of their own there; an installation
  from before stays with German.
- The database and its files can only be read by the service. If others could read them, the start changes that and says so.
- The German README: [README.de.md](README.de.md).

**Updating from 0.1.0:** replace the program and restart. No setting has to change. The way back is in [docs/deployment.md](docs/deployment.md#updating).

## 0.1.0 (2026-12-28)

The first version.

- **The feeder** for a Linux router reads the kernel's table of connections once a minute, listens for the end of short connections, and
  sends sums over HTTPS. Optionally it reads the DNS answers of the router, to know the names behind addresses. It opens no port and
  writes nothing to disk.
- **The server** gives networks names (operator and service), keeps sums in ever coarser steps in one SQLite file of limited size, and
  serves the page behind an OpenID Connect sign-in.
- **The page** (in German): who sends how much to whom, a table of the devices whose columns can be chosen and sorted, every device over time with
  its destinations, unusual traffic, settings. Categories, such as phones and computers, can be left out of the overview and the table.
  A click on a category in the diagram opens it: its devices one by one, with their destinations. Dark and light, with its own layout for the phone.
- **Devices are recognised** by what they say about themselves over mDNS (AirPlay, Google Cast, Home Connect, ESPHome, printers and
  others), their name in the DHCP lease and the manufacturer of the network card; names, roles and rooms can come from NetBox. The page says how
  a device was recognised, and a choice made there always wins.
- **Sign-in** tried with authentik, Keycloak, Authelia and Pocket ID; [docs/oidc.md](docs/oidc.md) has the steps for each.
- **For dashboards** (optional): bytes per destination of the last five minutes, without devices except those listed for it, with a key of its own. On request also how
  much each device moved, without the destinations of phones and computers.
- **Unusual traffic:** far more sent than usual, a new destination, a new device, a device that goes past the DNS at home. Pings to a
  DNS server do not count, and a server that never answers is listed as such, without a message. After a
  learning phase also as a message by Pushover, which names neither device nor destination, or by e-mail.
- **Known limits:** the page is in German only; it has run in one household, on a Debian router; OpenWrt was only tried in a container.
- **Privacy by kind of device:** destinations only of things such as speakers, TVs and game consoles, only totals of phones, computers and servers, nothing of guests.
