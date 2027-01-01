# Phase 0: measure

**Goal:** learn the real flow rate, and prove that every router model exports all its
flows. The peak rate is still an estimate, and it decides the hardware.

Phase 0 runs on the installed [pilot](PILOT.md). The pilot also stores and shows the flows,
but do not trust its totals until this page is done.

## The steps

| Step | Who | What | Done when |
|---|---|---|---|
| 1 | Builder | `flod` receives, decodes, measures and reports. `sudo flo routers health` prints it. `flogen` sends test flows | Records sent equal records decoded at 50,000, 100,000 and 250,000 a second |
| 2 | Builder | `flod read FILE` reads a generated capture, and its payloads are sent to nfdump's collector, `nfcapd`: `go test -tags e2e -run TestPT11 ./tests/e2e/` | Flows, packets and bytes agree |
| 3 | Maintainer | Gives the list of 10 to 20 pilot routers: each model and each position, with the address each one sends from | The list is in the private notes |
| 4 | Maintainer | Opens UDP 2055 and 4739 from those routers to the server | `sudo flo doctor` sees packets. They may be of routers that nobody has accepted yet |
| 5 | Router team | Sets two routers, one Cisco and one Juniper, to the [settings below](#router-settings) | Both show in `sudo flo routers list --waiting` |
| 6 | Maintainer | Accepts both. Takes a five-minute capture of each, and keeps it out of the repository | `flod` and nfdump agree on both captures: `FLO_CAPTURE=FILE go test -tags e2e -run TestPT11 ./tests/e2e/`. `/opt/flo/bin/flod read FILE` also names the flows that came before their template. The comparison leaves those out |
| 7 | Builder and maintainer | Open [First week](design/first-week.md) under Admin, or type `sudo flo routers check`. It says of each router whether fields, timeouts, clock, loss, roles and bytes are right, and what to type | Each check is Good, or Not known for a reason that you know. O-08 has a first answer |
| 8 | Router team | Adds the other routers, a few each day | `flo routers check` says "Nothing to fix" |
| 9 | Everyone | Leaves it running for one business week or longer. First week keeps each router with a Fix until it is mended | The peak is known |

Ask before step 5. A change on a router belongs to the people who run it.

**While flows come in, tell flo two things about the network.** Neither changes a total, so there is no hurry:

- **Name the servers that people ask about,** under Definitions, Servers, or with `flo import servers`. flo then counts the stored days for them too, so a name that comes a week
  later loses nothing while the flow records are there.
- **Look at the scopes of the IPv6 ranges** under Admin, Address data. A global range without one passes the firewall without NAT for flo. Where your firewall translates IPv6, give
  the range the scope `registered-internal`. Then look at Data quality: it should report no NAT gap that you know to be wrong.

## What to measure

For each router (sending address and observation domain):

- records and packets per second: recent, average, and the highest 10 seconds
- gaps in the sequence numbers, and records that arrived before their template.
  NetFlow v9 numbers packets, and IPFIX numbers records: work out each in its own way
- the time between templates, each change of a template, and the router's clock against
  the collector's
- active and inactive timeouts, as seen in the flows
- which fields each template has, above all: input and output interface, start and end
  time, bytes, packets, next hop, DSCP, TCP flags, application ID, direction, VRF
- the numbers of fields that flo does not know
- whether it sends option data: interface names, application names, sampling rate
- at a site with two routers on one LAN: what each one reports for a multicast packet, above all
  the output interface. Both may count it today ([why](../contract/flows.md))

**In the first capture of a Juniper router,** look at these. flo rests on them, and so far they come from documents and users alone. Take ten minutes, with a transfer that runs all the time:

- **Does the start repeat?** The records of one long flow have the same start, a new end, and only the bytes since the last record. When the bytes add up instead, flo cannot count them.
- **How far are two reports of one flow apart?** One active timeout is right. The first one can take up to a minute longer.
- **Do parts of one flow come twice?** Two records with the same ends in the same minute, with other bytes. See whether they have the same start, the same observation domain and the same source port.
- **Does each record say why it was sent** (field 136)? 2 is the active timeout. Without it, flo can take a second part with the same start for the next report of the first one.
- **Does it take every packet?** The option data says the rate, and the bytes of one interface agree with its counter.
- **Does the clock of the start move** when NTP corrects the clock of the router? Compare the start of one flow before and after.

For the collector: packets the kernel dropped on the socket, receive buffer size asked for
and granted, CPU and memory.

## Router settings

Start from the table in [requirements](design/requirements.md#collection). Test it on each
model before wide use. Two checks are on the router, because the collector cannot see them:

- **The flow table must never fill.** Entries needed are about the new flows per second,
  times the average life of a flow plus the inactive timeout. At 10,000 new flows a
  second, a 10-second life and a 15-second timeout, that is 250,000 entries. Some default
  tables are far smaller.
- **Look at how full the flow table is,** before and during the week, and whether the router names flows that it did not add.

## Rules

- **Report a sampling rate other than 1** as an error. Totals from sampled flows are wrong.
- **Report egress metering** as an error, unless an interface asks for it. Metering both directions doubles traffic within one router.
- **Where a router measures [both directions on its LANs](operations/routers.md#both-directions-on-the-lans), ask it first** which input interface it names for traffic that came out of the
  tunnel, also with an MPLS label. If it is the line to the Internet, or 0, the form is of no use there. Look too whether the destination of what came by its own line is the person or the router.
- **Keep each router on one worker.** Its templates and data must not be separated.
- **Bound everything:** templates remembered for unknown senders, queues, and packets waiting for a template.
- **Treat every packet as hostile.** Fuzz tests cover the path from packet to record.
- **Never print a real address in a test, an example or a commit.** A report of a real run stays outside the repository.

## Phase 0 is done when

- The peak rate is known, from 10 to 20 pilot routers that cover every model and position, over at least one business week.
- Every model exports under load without flow-table failures.
- Totals agree with nfdump on the same capture.
- O-08 in [DECISIONS.md](DECISIONS.md) has an answer.

Then the maintainer compares the measured rate with [the sizing](design/architecture.md#sizing),
and decides which routers come next.
