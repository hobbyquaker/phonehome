# Read access for dashboards

A dashboard, Home Assistant or a script may ask what flowed to and from each destination in the last complete five minutes. Off until there is a token.

**On the page:** Settings → Access for dashboards → Create token. Give it a name and choose what it may see:

| | |
| --- | --- |
| **Destinations in total** | how much the whole house exchanges with which service |
| **Single devices too** | in addition every device with traffic: name, MAC address, kind and amount (`busy` below) |

The token is shown once, with a `curl` line to try it. It works at once and until it is deleted, which also counts at once. One token for each dashboard: then a
single one can be taken away, and the list says when each was used last (to within ten minutes). There can be 20.

<picture><source media="(prefers-color-scheme: light)" srcset="screenshots/access-light.png"><img src="screenshots/access.png" alt="Settings, access for dashboards: two tokens with what they may see and when they were used last, each with a button to delete it"></picture>

    curl -H "Authorization: Bearer ph_…" https://phonehome.example.org/read/v1/destinations

```json
{
  "from": "2027-01-01T18:00:00Z", "seconds": 300,
  "total": {"up": 5210000, "down": 412000000},
  "dests": [
    {"name": "Netflix", "kind": "service", "up": 1900000, "down": 301000000, "hour": {"up": 21000000, "down": 3400000000}}
  ],
  "devices": [{"name": "tv", "dests": []}],
  "busy": [{"mac": "00:00:5e:00:53:23", "name": "laptop", "kind": "computer", "up": 80000, "down": 9000000, "dests": []}]
}
```

| Field | |
| --- | --- |
| `total`, `up`, `down` | bytes in the five minutes from `from`, seen from the house |
| `dests` | the 30 largest of the last hour. `kind` is `service`, `operator`, `unknown` or `total`; `total` is everything of devices without details, in one row |
| `hour` | the last sixty minutes |
| `devices` | only for the token in a file, see below; otherwise empty |
| `busy` | only for a token that may see single devices: every device with traffic, with MAC, name, kind and amount. Destinations only of devices recorded with details, **never of phones and computers** |

**Think of who sees the dashboard.** It shows which services are being used right now, and with single devices who is at home and busy.
Traffic of phones and computers is in the sums of the house. Where one of them went is never said, with one exception: it is named in `PH_READ_DEVICES` and its kind is recorded with details.

| Status | Meaning |
| --- | --- |
| 401 | wrong token, or a token for something else |
| 403 | from the reverse proxy, if it only lets some addresses in |
| 404 | no token is set up |
| 421 | the name in the address is not that of `PH_BASE_URL` |
| 503 | the router does not report, or does not count. Said openly, because a gap must not look like silence |

Names like "Unknown" or "DNS at Example" come in the language chosen for messages (Settings, Language); names of services and companies are the same in both.

A token opens nothing else. [examples/nginx.conf](../examples/nginx.conf) limits the address in addition: **a dashboard made later has to be added there**. New numbers come every five minutes; asking more often gives the same answer.
A small `v1` promise: fields may be added, none is taken away or renamed.

## A token in a file

For an installation that is set up by a script, one token can come from a file instead. It works beside those of the page, which shows it but cannot delete it.

    openssl rand -hex 32 | install -m 640 -g phonehome /dev/stdin /etc/phonehome/read-token
    # PH_READ_TOKEN_FILE=/etc/phonehome/read-token, then restart

What it may see is set by variables, and these count **only for this token**: `PH_READ_ALL=yes` adds `busy`. `PH_READ_DEVICES=00:00:5e:00:53:01=tv` puts single devices into `devices`,
under the word given there, and only if their kind is recorded with details. Its last use is known since the last start.

## Monitoring

`/healthz` needs no token. The status is 200 as long as the server runs, so look at `feeder`:

| `feeder` | |
| --- | --- |
| `ok` | |
| `late` | no report for ten minutes |
| `never` | no report yet |
| `not_counting` | the router does not count bytes (`nf_conntrack_acct`) |
| `error` | the feeder has reported an error; the page shows which |
