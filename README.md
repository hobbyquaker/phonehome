<p align="center">
  <img src="web/public/icon.svg" alt="" width="88">
</p>
<h1 align="center">phonehome</h1>
<p align="center"><b>Which device at home sends how much to whom?</b></p>
<p align="center">English · <a href="README.de.md">Deutsch</a></p>

The speaker in the kitchen, the TV, the camera, the washing machine: all of them talk to somebody all day. phonehome shows how much,
and to whom, and says something when a device suddenly behaves differently. It reads the counters your Linux router keeps anyway. No
packet capture, no cloud, no agent on the devices.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: light)" srcset="docs/screenshots/overview-light.png">
    <img src="docs/screenshots/overview.png" alt="Overview: bands from the devices on the left to the services on the right, as wide as the amount of data">
  </picture>
</p>

> **State:** young. It runs in one household and is shared as it is. The page speaks English and German; the documents are in English. The pictures show an invented household, the same one as in the demo.

## What it does

**A click opens a category.** Its devices one by one, and who each of them talks to.

<picture><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/group-light.png"><img src="docs/screenshots/group.png" alt="The category of speakers, opened: five speakers on the left, Amazon Alexa, metrics, Spotify and others on the right"></picture>

**Unusual traffic.** Far more sent than usual, a new destination, a new device, a device that goes past the DNS at home. On the page, and if you like as a message by
Pushover or e-mail.

<picture><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/events-light.png"><img src="docs/screenshots/events.png" alt="Unusual traffic: a camera sent far more than usual, a washing machine talks to a new destination"></picture>

| | |
| --- | --- |
| <picture><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/device-light.png"><img src="docs/screenshots/device.png" alt="One device over 30 days"></picture> **Every device over time.** What it sent and received, by service, for a day up to a year. Below it how each service was recognised, in which country, and the host names. | <picture><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/devices-light.png"><img src="docs/screenshots/devices.png" alt="All devices with their kind, address and amounts"></picture> **Knows your devices.** Speakers, TVs, consoles, appliances, cameras and phones are recognised by mDNS, DHCP name and manufacturer; names and rooms can come from NetBox, connected on the page. What you choose yourself wins. |
| <picture><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/settings-light.png"><img src="docs/screenshots/settings.png" alt="Settings: how closely each kind of device is recorded"></picture> **You decide how closely.** Services, only sums, or nothing at all, for each kind of device. | <picture><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/phone-overview-light.png"><img src="docs/screenshots/phone-overview.png" alt="The overview on the phone" width="190"></picture> <picture><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/phone-events-light.png"><img src="docs/screenshots/phone-events.png" alt="Unusual traffic on the phone" width="190"></picture> **On the phone too,** in a layout of its own, dark and light. [More pictures](docs/gallery.md) |

## Try it

A demo with ten weeks of an invented household. It needs no router and no sign-in, and contacts no other machine. With Go 1.27 and
Node 24 or newer:

```sh
git clone https://github.com/hobbyquaker/phonehome.git
cd phonehome
make demo        # http://127.0.0.1:8096
```

## How it works

```mermaid
flowchart LR
    devices["Devices at home"] <--> router
    subgraph router["Linux router"]
        kernel["Kernel: table of connections"] -- "once a minute" --> feeder["phonehome-feeder"]
    end
    router <--> internet(("Internet"))
    feeder -- "sums, over HTTPS" --> server["phonehome: names, sums, findings"]
    server --> page["Page in the browser"]
```

- **`phonehome-feeder`** runs on the router. Once a minute it reads the kernel's table of connections (conntrack), adds up in memory, and sends
  the sums. It opens no port, writes nothing to disk and touches neither firewall nor DNS. If the server is away, it keeps the sums of some hours.
- **`phonehome`** runs on another machine, in a small container for example. It knows which operator and which service is behind an address, stores
  the sums in one SQLite file, looks for the unusual, and serves the page behind a sign-in: one password, or your OpenID Connect provider.
- **Names (optional):** an address in a cloud says little. The feeder can read the **answers** of the router's own DNS server, so that
  "Amazon cloud" becomes "Alexa" ([docs/dns-names.md](docs/dns-names.md)).

**What it costs the router:** one round with 1,500 connections took 7 ms of processor time and 11 MB of memory, on a workstation; a small router takes
longer, and `phonehome-feeder -check` tells you how long on yours. The service runs with the lowest priority and hard limits. All numbers, also on
how exact the sums are: [docs/measurements.md](docs/measurements.md).

## What is stored, and what is not

A tool like this could easily become a way to watch people. So how closely a device is recorded depends on what it is:

| Device | Stored |
| --- | --- |
| Speakers, TVs, media players, game consoles, cameras, appliances and other things | sums per service or operator; host names per day, for 30 days |
| Phones, computers, servers, and everything not yet assigned | only how much, never to whom. The destinations do not even leave the router |
| Guests | nothing |

Never stored: single connections, exact addresses of the other side, lists of DNS questions. Every kind can be set to less or more on the
page; choosing less also deletes what is already there. Nothing about your home is asked outside: the list of network operators is fetched
as a whole. The database stays small, about 22 MB after a year with 30 devices. All of it, with how long: [docs/privacy.md](docs/privacy.md).

## What it cannot do

- See **what** is sent, or which app on a TV sends it.
- Name everything. Without a host name only the operator of a cloud is certain. Then the page says "service unknown" instead of guessing.
- See traffic that does not pass the router: between devices of one network, or over a mobile connection.
- Protect. It watches; it blocks nothing.

## Install it

You need

- a router with **Linux** on which you can run a program as root, amd64 or arm64 (a self-built one, for example, with Debian and nftables or iptables). Routers
  without root access, such as a FRITZ!Box, and those with BSD, such as OPNsense, do not work;
- a machine or container for the server, 512 MB of memory are plenty, with a **reverse proxy** that does TLS.

For the sign-in one user with one password is enough. If you have an **OpenID Connect provider**, use that instead; tried with authentik, Keycloak, Authelia and Pocket ID:
[docs/sign-in.md](docs/sign-in.md).

It has been in use with one self-built Debian router. **OpenWrt** should work but was only tried in a container; what is known is in
[docs/deployment.md](docs/deployment.md#openwrt).

Set up the server first, as a container (`ghcr.io/hobbyquaker/phonehome`, see [compose.example.yml](compose.example.yml)) or as a plain program with systemd, then
the feeder. [docs/deployment.md](docs/deployment.md) goes through it step by step, with a look before every change on the router and the way
back. The programs are in the [releases](https://github.com/hobbyquaker/phonehome/releases).

## Documents

| | |
| --- | --- |
| [Installation](docs/deployment.md) | server, reverse proxy, container, feeder on the router, updating, backup, when something is wrong |
| [Sign-in](docs/sign-in.md) | one password; or [OpenID Connect](docs/oidc.md) step by step for four providers, private CA, error messages |
| [All settings](docs/configuration.md) | every variable of server and feeder, NetBox |
| [Privacy](docs/privacy.md) | what is stored about whom, how long, and what leaves the house |
| [Names from DNS](docs/dns-names.md) | how "Amazon cloud" becomes "Alexa" |
| [Dashboards](docs/dashboards.md) | read access for a dashboard, monitoring |
| [Measurements](docs/measurements.md) | processor time, accuracy, size of the database |

## More

- [CHANGELOG.md](CHANGELOG.md), [CONTRIBUTING.md](CONTRIBUTING.md): how this repository relates to the development, and how to report a problem
- [SECURITY.md](SECURITY.md): security problems, please not as an issue

## Licence

phonehome is free software under the **GNU Affero General Public License, version 3 only** (`AGPL-3.0-only`); the full text is in
[LICENSE](LICENSE). In short: use it, change it and pass it on, under the same licence. Whoever runs a modified version for others has to
offer them its source code.

What is built in keeps its own licence; the texts are in
[internal/licenses](internal/licenses/THIRD-PARTY-LICENSES.txt) and come with `phonehome licenses`. Where the names of services and
operators come from is in [NOTICE.md](NOTICE.md).
