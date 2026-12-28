# Installing phonehome

Two parts: the **server** with the page in a small container of its own (Debian 13, 512 MB of memory and 4 GB of disk are plenty), and the
**feeder**, one program on the router. Set up the server first; without the feeder it shows an empty page and says so. The names and
addresses are examples.

## 1. Get the programs

The [releases](https://github.com/hobbyquaker/phonehome/releases) have both as static Linux programs for amd64 and arm64: `phonehome` (the server with the page in it) and
`phonehome-feeder`. Rename them to that after the download, and compare them with `SHA256SUMS`. The server also comes as a [container](#the-server-as-a-container).
The files in `examples/` named below are in the repository; `git clone` it, or download the source of the release.

From the source, with Go 1.27 and Node 24 or newer:

    make build        # bin/phonehome, bin/phonehome-feeder (amd64; for another router: GOOS=linux GOARCH=arm64 go build ./cmd/phonehome-feeder)

## 2. The server

    apt install nginx certbot ieee-data
    useradd --system --home-dir /var/lib/phonehome --shell /usr/sbin/nologin phonehome
    install -d -m 755 /opt/phonehome/bin
    install -d -m 750 -g phonehome /etc/phonehome
    install -d -m 700 -o phonehome -g phonehome /var/lib/phonehome
    install -m 755 phonehome /opt/phonehome/bin/
    openssl rand -hex 32 | install -m 640 -g phonehome /dev/stdin /etc/phonehome/feed-token

| File | Goes to |
| --- | --- |
| [examples/phonehome.env](../examples/phonehome.env) | `/etc/phonehome/phonehome.env` |
| [examples/phonehome.service](../examples/phonehome.service), `phonehome-operators.service`, `phonehome-operators.timer` | `/etc/systemd/system/` |
| [examples/nginx.conf](../examples/nginx.conf) | `/etc/nginx/conf.d/phonehome.conf`; put the address of the router at `allow` |

### Certificate

The certificate has to exist before nginx starts with the second part of its file. With a certificate authority of your own
always name it, otherwise certbot asks Let's Encrypt and tells it your internal names:

    certbot certonly --webroot -w /var/www/acme -d phonehome.example.org --server https://ca.example.org/acme/acme/directory \
        --deploy-hook "systemctl reload nginx"

The service has to trust that authority for the sign-in too: install it in the system, or set `PH_OIDC_CA_FILE`.

### Another reverse proxy

Any proxy will do that runs **on the same machine** (phonehome listens on `127.0.0.1` only), passes on the name (`Host`) and does not buffer `/api/stream`.
With Caddy this is all; it gets the certificate itself, from Let's Encrypt for a public name:

    phonehome.example.org {
        @stranger {
            path /feed/*
            not remote_ip 192.0.2.1
        }
        respond @stranger 403
        reverse_proxy 127.0.0.1:8096
    }

A proxy in a container of its own cannot reach that address. Give it the network of the host, or put phonehome into the network of the proxy
(`network_mode: "container:<proxy>"`); then there are no names from mDNS.

### Sign-in

**One user, one password** needs nothing else. `phonehome hash-password` asks for the password and prints its hash; the name goes into `phonehome.env` (`PH_LOGIN_USER`, `PH_LOGIN_PASSWORD_FILE`):

    /opt/phonehome/bin/phonehome hash-password | install -m 640 -g phonehome /dev/stdin /etc/phonehome/login-password

The reverse proxy has to say where a request comes from (`X-Forwarded-For`), because wrong passwords are counted by address. nginx does with the file above, Caddy by itself. More: [sign-in.md](sign-in.md).

**Or OpenID Connect:** set up a client at your provider with the redirect URI `https://phonehome.example.org/auth/callback`, put issuer, client ID and the allowed accounts into
`phonehome.env`, and the client secret into a file:

    install -m 640 -g phonehome /dev/stdin /etc/phonehome/oidc-client-secret

**[oidc.md](oidc.md)** has the steps for authentik, Keycloak, Authelia and Pocket ID, a certificate authority of your own, and what the error messages mean.

### Start

    systemctl daemon-reload
    systemctl start phonehome-operators.service      # the list of operators, about 11 MB; without it most targets are unknown
    systemctl enable --now phonehome phonehome-operators.timer
    curl -s https://phonehome.example.org/healthz    # {"feeder":"never","status":"ok"}

`/healthz` needs no sign-in. For monitoring look at `feeder`: `ok`, `late` (no report for ten minutes), `never`, `not_counting` (the router
does not count bytes) or `error`. The status is 200 as long as the server runs.

### What kind of device something is

The kind decides how closely a device is recorded. The first of these that knows it counts:

1. chosen on the page,
2. role in NetBox (chosen on the page under Settings, or `PH_ROLE_KINDS`); a virtual machine there without a role of that list is a `server`,
3. what the device says about itself (`PH_MDNS`: AirPlay, Google Cast, Home Connect, ESPHome, Aqara, Elgato, network printers), name in the DHCP lease, manufacturer of the network card: rules in `internal/detect/devices.yml`, manufacturers from `PH_VENDORS_DIR`
   (`apt install ieee-data`). Echos, LG televisions and appliances of Bosch and Siemens need nothing else,
4. a made-up MAC address: without a name a `phone`, with a name `unknown`, whatever the network says,
5. network (`PH_NETWORK_KINDS`), otherwise `unknown`.

What a device says about itself never makes a phone or computer something else: their DHCP name comes first, and services that a computer may offer too
(printer sharing, HomeKit, Matter) are not asked for. The name it says goes before the DHCP name and after NetBox.

A network of the kind `guest` comes before 2 to 5. The page says how a device was recognised. A manufacturer that also builds phones or computers never leads to details; the exception is
Amazon, which also builds tablets.

`network` is for switches and access points. Ubiquiti, Zyxel, Ruckus and Edgecore are recognised by the manufacturer. TP-Link also builds cameras
and network cards: those switches need their role in NetBox assigned or the choice on the page. Do not use it for a router with NAT: its traffic is that of the
devices behind it, people's included. A switch that never talks to the internet does not appear at all.

| Kind | Default |
| --- | --- |
| `speaker`, `tv`, `player`, `console`, `appliance`, `camera`, `network`, `thing` | services: sums per service or operator, host names for 30 days |
| `server`, `computer`, `phone`, `unknown` | totals only |
| `guest` | nothing at all |

With `PH_LOCAL_DNS=true` the page also shows the name a device has in the DNS of the house. The server asks the resolver of its own machine for
the private addresses (reverse lookup): that resolver has to know them, and it should not pass such questions on to the outside. From NetBox come model and room.

With `PH_NETWORK_KINDS=iot=thing,guest=guest` a network that holds only things needs no work on the page. Do not do that for a network
in which phones are too.

### Dashboards and monitoring

A dashboard may read what flows to whom right now, with a key of its own: [dashboards.md](dashboards.md). `/healthz` is there for monitoring, without a sign-in.

### The server as a container

Instead of the user, the folders and the service above: `ghcr.io/hobbyquaker/phonehome` for amd64 and arm64, with
[compose.example.yml](../compose.example.yml).

    cp compose.example.yml compose.yml
    cp examples/phonehome.env phonehome.env          # address, sign-in
    mkdir -p secrets
    openssl rand -hex 32 > secrets/feed-token        # the same one goes to the router
    docker compose run --rm phonehome hash-password  # one password: prints its hash ...
    cat > secrets/login-password                     # ... paste it, Enter, Ctrl-D. With OpenID Connect instead: secrets/oidc-client-secret
    chown -R 65532 secrets && chmod -R u=rX,go= secrets
    apt install ieee-data                            # or take PH_VENDORS_DIR and its volume out
    docker compose run --rm phonehome update-operators
    docker compose up -d

It runs with the network of the host: it listens on `127.0.0.1:8096` only and refuses anything else, because the reverse proxy
(nginx as above, or another one) does the TLS; and it asks the devices of the local network for their names, which does not work through a
bridge. Repeat `update-operators` about once a week, for example with cron. The feeder is not in the image: it belongs on the router.

## 3. The feeder on the router

It reads the kernel's table of connections once a minute, listens for the end of connections, and, if switched on, reads the DNS answers the router gives.
It opens no port, writes nothing to disk and changes neither firewall nor DNS.

**Look first, change nothing:**

    sysctl net.netfilter.nf_conntrack_acct net.netfilter.nf_conntrack_count net.netfilter.nf_conntrack_max
    cp /proc/loadavg /root/loadavg.before; nproc; free -m

**Switch on counting.** This is the only change to the router itself. Only connections opened afterwards have counters, so it takes about a day
until long ones are complete:

    sysctl -w net.netfilter.nf_conntrack_acct=1
    echo 'net.netfilter.nf_conntrack_acct = 1' > /etc/sysctl.d/60-phonehome.conf

At the start of the system the module may not be loaded yet when this file is read. Then add `nf_conntrack` to `/etc/modules-load.d/phonehome.conf`, and check
the value after the next restart of the router. If it is missing the page says so in red.

**Install, first without a service:**

    install -m 755 phonehome-feeder /usr/local/bin/
    install -m 644 phonehome-feeder.env /etc/phonehome-feeder.env        # interfaces, address of the server
    install -m 600 /dev/stdin /etc/phonehome-feeder.token                # the same token as on the server
    set -a; . /etc/phonehome-feeder.env; set +a
    PHF_TOKEN_FILE=/etc/phonehome-feeder.token phonehome-feeder -check   # one round, prints numbers, sends nothing

`-check` prints the time for the round, processor time and memory **on this router**. Compare with the table in [measurements.md](measurements.md).

**Then as a service:** `examples/phonehome-feeder.service` to `/etc/systemd/system/`, with the address of the server at `IPAddressAllow`.

    systemctl daemon-reload && systemctl start phonehome-feeder && journalctl -u phonehome-feeder -f

Look at `systemctl status phonehome-feeder` (memory, processor time) after an hour and at an evening with much traffic. Only then
`systemctl enable phonehome-feeder`.

**Names from DNS** are a second step: `PHF_DNS_INTERFACES`. Measure again, see [dns-names.md](dns-names.md).

### OpenWrt

**Nobody has run phonehome on a real OpenWrt router yet.** What is known: the feeder starts there and delivers its reports (tried in a container with OpenWrt's userland,
on the kernel of a PC). What is different from the steps above:

- There is no systemd. [examples/phonehome-feeder.init](../examples/phonehome-feeder.init) goes to `/etc/init.d/phonehome-feeder`, the program to `/usr/bin/`. It then runs as root and without
  the limits of the unit.
- `apk add kmod-nf-conntrack-netlink` (`opkg install` on older versions); without it the table cannot be read.
- `sysctl.d` is read there too. The leases are in `/tmp/dhcp.leases`; the interfaces are called `br-lan` and the like.
- The releases have amd64 and arm64. For others: `CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build ./cmd/phonehome-feeder` (or `GOARCH=mipsle GOMIPS=softfloat`). It builds, about 8 MB; it has not been run.
- It wants 10 to 16 MB of memory. A router with 64 MB is too small.
- With **software flow offloading** the firewall of OpenWrt goes on counting; with **hardware offloading** the kernel may not see the packets, and sums would be far too small. Compare them with a download
  of a known size.

If you try it, please say how it went.

### Way back

    systemctl disable --now phonehome-feeder
    rm /etc/systemd/system/phonehome-feeder.service /usr/local/bin/phonehome-feeder /etc/phonehome-feeder.env /etc/phonehome-feeder.token
    systemctl daemon-reload
    rm -f /etc/sysctl.d/60-phonehome.conf /etc/modules-load.d/phonehome.conf
    sysctl -w net.netfilter.nf_conntrack_acct=0

Nothing else was touched. `nf_conntrack_acct` may also stay on: it costs a few bytes for every connection.

## Updating

Read [CHANGELOG.md](../CHANGELOG.md) and make a backup: the database is migrated at the start, and an older program may not understand it.

- **Program:** `systemctl stop phonehome`, replace `/opt/phonehome/bin/phonehome`, start. **Container:** `docker compose pull && docker compose up -d`.
- **Feeder:** replace `/usr/local/bin/phonehome-feeder`, `systemctl restart phonehome-feeder`. Server first, then feeder. If the two do not fit together the server refuses the reports
  and says which side is older.

While the server is away the feeder keeps up to 20,000 rows in memory, a few hours for a house: an update loses nothing. A restart of the feeder loses what it has not sent yet.

**Back:** stop, put back the old program **and** the database from before, start.
From 0.3 to 0.2 the old program also understands the newer database. Tokens for dashboards made on the page then do not work, only the one in `PH_READ_TOKEN_FILE`; they work again with 0.3.
From 0.2 to 0.1 the old program also understands the newer database, so nothing counted since has to be lost. But 0.1 only knows OpenID Connect and only a NetBox set by variables:
if yours is entered on the page, set `PH_NETBOX_URL`, `PH_NETBOX_TOKEN_FILE` and `PH_ROLE_KINDS` **before** you start it. Without the categories from there it would delete the destinations of those devices.

## Backup

Everything worth keeping is in the data directory: `phonehome.db`, and `audit.log`. **If NetBox was entered on the page, its token is in the database and so in every copy**: keep copies where only you can read them (`umask 077`). The other files come back by themselves. Do not copy the database while the service runs; this makes
a clean copy at any time (`apt install sqlite3`):

    umask 077
    sqlite3 /var/lib/phonehome/phonehome.db "VACUUM INTO '/root/phonehome-$(date +%F).db'"

In the container, where there is no shell:

    docker compose stop && docker compose cp phonehome:/data/phonehome.db . && docker compose start

Settings and secrets are in `/etc/phonehome` (or `phonehome.env` and `secrets/`). To restore, stop the service, put the file back, remove `phonehome.db-wal` and `phonehome.db-shm` if they are there, and give
the file to the user `phonehome` (65532 in the container). A new token goes into both files, then restart both services.

## If something is wrong

| What you see | Look at |
| --- | --- |
| "The router does not count bytes" | `sysctl net.netfilter.nf_conntrack_acct` on the router |
| "no longer reports" | `journalctl -u phonehome-feeder`: wrong token (401), wrong name in `PHF_SERVER` (421), `allow` in nginx (403), certificate |
| "the table of connections is too large at the moment" | something opens very many connections (a scan?); `PHF_MAX_CONNECTIONS` |
| Nearly everything is unknown | the list of operators: `systemctl status phonehome-operators` |
| No names of hosts | `PHF_DNS_INTERFACES`; devices that ask another DNS server or use encrypted DNS never show any |
| A device is missing | it has not talked to the outside, or its category is "not recorded" |
| The page shows old numbers until it is loaded again | `proxy_buffering off` |
| Sign-in is refused | [sign-in.md](sign-in.md#when-it-does-not-work), [oidc.md](oidc.md#when-it-does-not-work) |
| The sums are far too small | offloading: connections that a flowtable or the network card forwards past the kernel are only counted if the flowtable has `counter` |
| The journal is full of 421 | the name in `PHF_SERVER` or the proxy's `Host` is not that of `PH_BASE_URL` |
