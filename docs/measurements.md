# Measurements

Measured on a workstation, **not on a router**. They compare variants and show that nothing grows without limit; they say nothing certain about
a small router processor, which may need several times as long. `phonehome-feeder -check` gives the numbers of the router itself.

`make measure` and `make test-kernel` repeat them. They use the real program against the real kernel, in namespaces of its own.

## Processor time and memory

2026-12-27, Linux 6.6 under WSL2, 30 devices, end messages on, DNS socket open, report and HTTP included, mean of ten rounds. Load of the machine
between 3.3 and 6.8 from other work, on a machine with many cores.

| Connections in the table | Limit | Processor time per round | Duration of a round | Largest memory |
| --- | --- | --- | --- | --- |
| 1,500 | 20,000 (default) | 7 ms | 65 ms | 10.9 MB |
| 20,000 | 20,000 | 27 ms | 81 to 105 ms | 14.2 MB |
| 65,536 | 20,000: the round is left out | 2.7 ms | 51 to 71 ms | 14.5 MB |
| 65,536 | 100,000: read completely | 86 ms | 130 to 152 ms | 16.1 MB |

At one round a minute 7 ms are 0.01 % of a core. Most of the duration is waiting for the kernel. The numbers do not contain what the kernel itself does
for counting (`nf_conntrack_acct`) and for the DNS filter on every packet that leaves.

An earlier run at a load of 70 to 110 gave 23 ms for 1,500 connections: only compare numbers from a quiet machine.

## Is it right?

Traffic of a known size through a small router with NAT, compared with the counters of the network card:

| | On the wire | Counted | Difference |
| --- | --- | --- | --- |
| sent | 282,792 B | 282,228 B | 0.2 % |
| received | 3,907,500 B | 3,907,000 B | 0.01 % |

The rest is ARP and packets that belong to no connection.

**Short connections** (20 broken off TCP connections, 20 DNS and 20 NTP questions; round 45 s later): looking once a minute alone sees **nothing** of 61,720 B.
With the kernel's end messages it is about 99 %. That is why `PHF_EVENTS` is on by default. TCP connections that end normally stay in the table for two
more minutes and are seen either way.

## Size of the database

A year with 30 devices, every table filled for as long as it is kept, 45 host names per device and day (`go test ./internal/ingest -run SizeOfAYear -v`):

| | Kept | Rows | Size |
| --- | --- | --- | --- |
| 5 minutes, 4 destinations per device | 7 days | 241,920 | 6.4 MB |
| hours, 6 destinations | 90 days | 388,800 | 10.2 MB |
| days, 15 destinations | for ever | 164,250 a year | 4.1 MB a year |
| host names per day | 30 days | 40,500 | 1.2 MB |
| **together** | | | **22 MB** |

How many destinations a device has in a slot is an estimate. If it is wrong: the database never grows beyond `PH_MAX_DB_MB` (200 MB). When that is reached the finest
sums are deleted first; a test fills a database to the limit and checks that new sums still arrive.
