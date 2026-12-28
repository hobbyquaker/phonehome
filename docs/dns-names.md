# Names from DNS answers

An address in a cloud says little. The name the device has asked for just before says much more. The feeder can read the **answers of the
router's own DNS server** on chosen interfaces (`PHF_DNS_INTERFACES`). Off by default.

## How

- A socket with a filter in the kernel: only packets that leave this machine from port 53 (UDP and TCP), no fragments. Nothing else is copied to the
  program. dnsmasq is not touched and does not notice.
- For every device the feeder remembers which name led to which address, for as long as the answer is valid (at least ten minutes), in a table of limited
  size. With aliases (CNAME) the name that was asked for counts.
- When a connection appears, the name goes with it. If a device has asked for several names with the same address, all of them (up to three) are
  passed on, and the page says "oder". It does not guess.
- Too many answers at once are dropped, and counted as dropped. The router's DNS never waits.

## What leaves the router

Names only of devices the server has classed as a thing or a TV. The feeder gets that list from the server and keeps it in memory;
**without a list, no names at all**. An answer to any other device is thrown away at once. In the settings of the feeder an interface can be limited to
`:totals`, which nothing on the server can lift.

Questions are never recorded as such: a name without traffic to it leaves no trace. Stored are sums per device, service, name and day, at most 100 names per
device and day (the rest as "weitere Namen"), for 30 days (`PH_HOSTS_DAYS`).

## What it does not see

- Devices that ask another DNS server, in the house or outside, and devices with encrypted DNS. Questions to known public resolvers show up as "umgeht unser DNS"; pings to them do not count, and a server that never answers is named as such.
- Names from before the start of the feeder, or while the table of connections was too large to be read. Then only the operator is known.
- Answers over TCP that are split into several packets.

## What it costs

While the socket is open the kernel offers it every packet that leaves through that interface, and runs a filter of 20 instructions on it. For a router with
little power and fast traffic to the media network this can matter. It has **not** been measured on a router; measure before and after:

    mpstat -P ALL 10 6        # during a large download by a device behind that interface; look at %soft

`CAP_NET_RAW` is needed for it. Without names remove that capability from the unit.
