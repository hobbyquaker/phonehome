# What is stored about whom

phonehome watches the traffic of a home, and other people live there too. **Tell them.** This page says what they can be told.

## By kind of device

| | Things: speakers, TVs, players, consoles, appliances, cameras, network gear | Phones, computers, servers, unknown devices | Guests |
| --- | --- | --- | --- |
| How much, per five minutes | 7 days | 7 days | – |
| How much, per hour | 90 days | 90 days | – |
| How much, per day | for ever, until the database is full | the same | – |
| To which service or operator | with every sum above | **never** | – |
| Host names, per day | 30 days (`PH_HOSTS_DAYS`) | **never** | – |
| Which country and operator, since when | as long as the device is known | **never** | – |
| Unnamed networks (`/24` or `/48`) | 7 days after the last contact | **never** | – |
| Findings | a year | only "new device" | – |

These are the defaults. They can be changed for each kind on the page. **Whoever chooses "Dienste" for phones sees where people go**; that is possible, and it is why it is
not the default. Choosing less deletes the past at once: destinations, names and findings are gone, only sums stay.

A console, TV or speaker belongs to somebody too: it shows when it is used, and what for.

## About every device that is not a guest

MAC and IP address, network, name in the DHCP lease, name and model it announces itself (mDNS), first and last time it was seen, and the name and kind given on the page.
"Gerät vergessen" removes all of it. If the device talks again it appears again.

## About those who sign in

Name, user name and subject for as long as the session lasts (12 hours). `audit.log` in the data directory notes sign-ins and changes with user name and time.
It is never shortened by itself.

## Never

Contents, single connections, exact addresses of the other side, lists of DNS questions. The feeder on the router enforces it as well: destinations of a device that
has only sums do not leave the router, and `:totals` in its settings cannot be lifted from the server.

## What leaves the house

- `update-operators` fetches a public list from iptoasn.com, as a whole. Nothing is ever looked up one by one.
- Messages, if set up. **Pushover** only learns what kind of thing happened, never which device or where to. **Mail** goes to your own address and names device, service
  and amounts; use it with a server you trust.
- The provider of the sign-in learns who signs in and when, if it is outside.

Nothing else. The page loads nothing from other servers.
