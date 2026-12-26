# Working with hirdir, vakr and sunstone

**Recommendation: flo is a standalone app.** When hirdir is present it supplies places and routers. vakr supplies interface names for the routers it polls. flo fills every gap itself, so it also runs with neither.

This is based on reading the code and documentation of vakr 0.22.0, hirdir, sunstone 0.18.0 and the shared [exchange format](https://github.com/robert-patrick-texas/netops-contract) on December 26, 2026. Nothing was run against a live copy of any of them.

## Why not an add-on to vakr

- **Timing.** vakr’s [design target](https://github.com/robert-patrick-texas/vakr/blob/main/tool-blueprint.md) is 4,000 devices and 100,000 interfaces. The current release, 0.22.0, has only the early profile for about 100 devices. flo should not have to wait for the larger one.
- **Purpose.** vakr lists NetFlow as [out of scope](https://github.com/robert-patrick-texas/vakr/blob/main/docs/features.md). Its Python and SQLite base suits polling, not a stream of flow records.
- **The shared pattern.** vakr, hirdir and sunstone each run alone and exchange files. An add-on would be the exception.

The cost is a second installation, and a second set of users until all the tools share single sign-on.

## What each tool can supply

| flo needs | Take it from | If that is missing | State today |
| --- | --- | --- | --- |
| Regions, sites, routers | hirdir | vakr, then flo or CSV | hirdir can write the file now |
| Locations in a site | hirdir | flo or CSV | vakr leaves locations out on purpose |
| Interface names, descriptions, speeds, numbers and addresses | vakr | flo's own SNMP, the router's own table, or CSV (P-06) | Readable now with a read-only kiosk token. The raw port speed needs one call for each interface |
| Circuits and their rates | hirdir | Entered in flo | Included in the hirdir file |
| Address each router sends flows from | flo | None | The shared format carries only management addresses. For a router that vakr polls, vakr lists every interface address, so flo can propose the match |
| SNMP credentials | flo | None | No tool shares them, which is right |
| Users and roles | flo | None | No tool offers a shared sign-in yet |

**sunstone is not a source.** It draws what hirdir gives it and writes no file for others. It is better placed to use flo, for example by linking a map connection to the traffic on it.

## Rules flo should follow

The other tools already agreed these, so flo adopts them:

- **Read hirdir’s exchange file, not its database or its inventory API.** The file is called a bundle. A person ticks a box in hirdir for each router flo should have. hirdir already supports this for any tool, so it needs only a new entry for flo, not new code. The entry has the kind `registered` and a short name. A person then marks each item as confirmed in hirdir; later, flo can report that itself.
- **Store hirdir’s key on every router and site.** Names and addresses change; the key does not.
- **A person confirms each first match.** flo proposes pairs by name, address or site code and never guesses.
- **Missing does not mean deleted.** Only a record marked as ended is retired in flo.
- **Measure utilization against the circuit’s rate, not the port’s speed.** A full 100 Mb/s circuit on a 1 Gb/s port is 100% used.
- **Share the look and the clock.** Use the same nine shared themes and one master time zone.

## Gaps to plan for

- **vakr will reach full coverage in steps.** Choose the interface source for each router, not once for the whole system. As vakr takes on a router, flo stops asking that router. flo’s own SNMP polling then stays only for sites that run without vakr. vakr is validated on Cisco IOS XE only. It polls other devices with the standard tables, but nobody has tested Junos, so test that early.
- **vakr can be a day behind after a restart.** It looks for renumbered interfaces every 24 hours by default, and a viewer account cannot ask it to look sooner. Its setting can be as short as 30 seconds for each device. When flo sees an unknown interface or a restart, it should ask the router itself, or use a vakr operator account.
- **The routers may offer a better answer.** Cisco IOS XE can send its [interface table](https://www3-realm.cisco.com/en/US/docs/ios-xml/ios/fnetflow/command/fnf-m1.html) along with the flows, every 10 minutes by default. That would keep names current without SNMP. Test on each model in Phase 0 what the table contains.
- **A router’s sending address needs a person once.** flo can suggest a match when the address equals the management address. The same holds for any interface address that vakr knows. Otherwise someone picks the router from the waiting list.
- **vakr's token for machines is its kiosk token.** It is read-only and sent as a bearer token. It ends after 30 days by default and 365 at most, so flo warns before it does.
- **The exchange format is still a draft, version 1.4.1.** Keep flo’s reader in one package, so a change to the format touches one place.


## The alternative

Leave SNMP polling out of flo and rely on vakr alone. That leaves one poller, one credential store and less to build. The cost is that flo without vakr would know interfaces only by number, unless the routers send their interface table with the flows. If the Phase 0 test shows that they do, this becomes the better choice, and flo’s own SNMP can go again (O-08). The pilot has it, off for each router until it gets a credential.
