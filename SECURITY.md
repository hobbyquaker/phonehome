# Security

## Reporting a problem

Please report a vulnerability **privately**, through GitHub's private vulnerability reporting:
[Report a vulnerability](https://github.com/hobbyquaker/phonehome/security/advisories/new) (the "Security" tab of
the repository). Do not open a public issue for it.

Say which version it is about, what somebody can do that they should not be able to do, and how to reproduce it.
phonehome is maintained by one person in their spare time: you will get an answer, but not within a guaranteed
time. A fix comes with the next version and is named in the changelog; you are credited if you wish.

## Supported versions

Only the newest version gets fixes.

## What phonehome does and does not protect against

- The **feeder** runs on the router with `CAP_NET_ADMIN` (the kernel shows the table of connections only with it) and, for names from DNS,
  `CAP_NET_RAW`. It reads packets that any device at home can influence. A way to crash it, to make it use more than its limits, or to run code in
  it is a vulnerability.
- The **server** listens on the loopback address only and expects a reverse proxy with TLS in front. Whatever somebody without a sign-in can read or
  change is a vulnerability, except `/healthz`, which says whether the server and the feeder are alive.
- **Data that should not be there** is one too: destinations of a device that is recorded with totals only, or anything about a guest.
- With **one password** instead of a provider there is no second factor. A way around the limit for wrong passwords, or to learn the password or its hash, is a vulnerability.
  That many addresses together can block signing in for 15 minutes is known.
- The **token for NetBox** entered on the page is in the database in clear text. A way to read it through the page is a vulnerability.
- Everybody who may sign in sees everything and may change everything. There are no roles.
- phonehome watches and blocks nothing. A device that hides its traffic from it is a limit, not a vulnerability.
