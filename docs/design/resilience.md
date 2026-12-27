# Resilience and where flo runs

**Decided December 26, 2026: build pattern A first, then pattern B.** Most deployments will use one of these. Pattern C and the small voting VM between B and C stay on the roadmap. In B, both databases receive every flow directly, so a failure needs no database switch.

|  | A. One VM | B. Two VMs, primary and backup | C. Three VMs, database cluster |
| --- | --- | --- | --- |
| Host fails | Collection and searches stop | The backup collects and answers searches | The other two carry on |
| Flows lost | All sent while it is down | Those sent until routing moves | Those sent until routing moves |
| Labels, users and settings | Unavailable | Read-only until someone promotes the backup | Fail over by themselves, with extra software |
| Two hosts fail | Not applicable | Everything stops | Collection and searches go on. New flows wait in the spool |
| Copies to store | 1 | 2 | 3 |
| Work to run it | Low | Medium | High |

## Where flo can run

**One package, three places.** The same `.deb` installs on a physical host, in a VM, or in an Incus system container that runs Ubuntu 26.04. An Incus container runs systemd and apt like a normal host, so self-update and unattended upgrades should work inside it unchanged. Development targets the package on a physical host or VM. Running in a container is covered by an administrator guide, not by separate code.

| Place | Use it when |
| --- | --- |
| VM, installed directly | The default. The VM already separates flo from other work |
| Physical host, installed directly | flo has the host to itself |
| Physical host, Incus container | The host also runs other tools, or you want snapshots without VMs. Moving the container to another host usually means stopping it |
| Incus container inside a VM | The site runs its containers in VMs, so the VM can move between hypervisors while the container keeps running |

**Anycast is optional and off by default.** Without it, the service address is a second address on the host, and routers send there. Turning on BGP later does not change any router’s export settings, provided the address is not taken from the host’s own subnet.

### Container guide: networking

In this guide, “host” means the system that runs Incus, whether that is a physical host or a VM.

- **When the host is a VM,** let the hypervisor’s virtual switch accept the container’s MAC address. Or use an Incus `routed` or `ipvlan` network device, which [shares the host’s MAC address](https://github.com/lxc/incus/blob/main/doc/reference/devices_nic.md).

* **Use a host bridge.** The container gets its own address on the same network as the router, so BGP and BFD peer directly. Run the BGP service (FRR, from Ubuntu) inside the container, where flo’s health check can withdraw the route.
* **An Incus bridge works only with address translation off.** Routers must then have a route to the container’s network, and BGP and BFD run over more than one hop. With translation on, flo could see the host as the sender and lose which router sent each flow.
* **Do not use Incus’s own BGP feature for the service address.** Incus [can announce container addresses](https://github.com/lxc/incus/blob/main/doc/howto/network_bgp.md), but it knows nothing about the collector’s health.

### Container guide: the container host

- **The receive buffer is set on the host.** Linux makes `net.core.rmem_max` read-only inside a container. `flo doctor` must detect a small value and print the command to run on the host.
- **Set limits.** Give the container fixed memory and CPU limits, or ClickHouse and other work on the host will compete.
- **Put the databases on their own volume.** Prefer LVM with ext4 or XFS. ZFS and Btrfs copy blocks on every write, which adds work for a database that writes constantly.
- **Patch the host too.** The container uses the host’s kernel, so kernel fixes and reboots belong to the host. The host needs its own unattended upgrades, and `flo check health` cannot see a waiting host reboot.
- **A snapshot is not a backup.** It sits on the same disk, and going back to one loses every flow since.
- **Two containers on one host are not pattern B.** Both stop with the host.

### Testing the guide

**Not built yet:** the pilot has the guide alone. Later, scripts in the repository provision the test systems and follow the guide. This is an **optional step in the release process**, chosen for some major releases. It never blocks a release that skips it, and the release notes say when it was last run.

1. Create an Incus VM with Ubuntu 26.04 and install the `.deb` in it. This covers the direct install.
2. Create a second Incus VM, set up Incus inside it, and create the flo container there. This covers a container in a VM. The buffer setting is changed in that VM, so the real host is not touched.
3. Send generated flows to both, and compare the records sent with the records stored.
4. Optionally, add a small container that runs FRR as the router, and check that the service address is announced and withdrawn.
5. Remove everything the scripts created.

Administrators can then use the same provisioning scripts for a real installation. The guide describes what the scripts do, so the two are less likely to drift apart.

## Use a service address from the first day

Give the collector its own IPv4 and IPv6 address, separate from the VM’s address, even with one VM. Every router sends to it. Moving from A to B or C then changes routing, not router settings.

- **Receive on the service address, but ask from the VM’s own address.** SNMP replies to a shared address could reach the wrong VM.
- **Use a second service address for the web interface.** It follows the primary role, which can differ from where flows arrive.

## Pattern B: the routing

Anycast suits flows well, because they are one-way and have no session to break.

- **iBGP and eBGP need different settings.** AS-path prepending works between autonomous systems. Inside one, set a lower local preference for the backup. A higher local preference or weight elsewhere overrides prepending.
- **A simpler choice is prefix length.** The primary announces the exact address, a /32 or /128. The backup announces a slightly larger range, such as a /31 or /127. Routers always choose the more specific route, whatever the BGP settings. The network must accept prefixes this small, and the range must hold nothing else.
- **Tie the announcement to the collector’s health, not the VM’s.** Withdraw it when the collector stops receiving or its spool disk is nearly full. Do not withdraw it when only the database is down, because the spool covers that. If the backup is unhealthy too, keep announcing.
- **Use BFD.** BGP alone can take up to 180 seconds to notice a dead peer with common default timers. BFD can cut that to about a second. Flows sent in the gap are lost.
- **Return slowly.** The old primary should announce again only after it has been healthy for about 5 minutes. This stops traffic from flapping.
- **Limit what the VMs may announce.** The network should accept only the service addresses from them.

### Templates decide how clean the switch is

NetFlow v9 and IPFIX records cannot be read without a template, and each router sends its templates only every so often. After a switch, the backup would receive flows it cannot read, possibly for 10 minutes.

1. Each collector sends the templates it learns to the other one.
2. A collector keeps unreadable packets for a short time and reads them once the template arrives.
3. Set the routers to resend templates every 60 seconds.

## Pattern B: the database

**Do not use ClickHouse’s own replication with only two VMs.** It relies on a coordinator called Keeper that needs a majority. With two nodes, losing the wrong one, or either one if both run Keeper, leaves the survivor [readable but refusing new writes](https://oneuptime.com/blog/post/2026-03-31-clickhouse-handle-keeper-quorum-loss/view). That is exactly when the backup is needed.

**Instead, each collector delivers every batch to both databases.** Flow records are only ever added, never edited in normal use, so the two copies need no leader:

- The collector that receives a flow writes it to its spool, then sends it to each database separately.
- If one database is down, its queue waits while the other continues. When it returns, it catches up.
- Each batch has an identifier, so a batch sent twice is stored once.
- If the network splits and both collectors receive different routers, nothing conflicts. Both databases end up with everything.

This improves on holding flows until the primary returns: operators can search on the backup during the outage.

PostgreSQL is different, because people edit labels, groups, users and settings. It keeps one writer and copies changes to the backup continuously.

**Catches**

- The backup needs the same size VM and disk as the primary.
- Commands that change stored flows, such as clearing a tag or rebuilding categories, must run on both databases. Keep a job list so a database that was down applies them later.
- A database that is catching up has gaps. Each page should show how far its data is complete.
- The spool must hold the longest outage you accept. At 100,000 records per second and 80 bytes each, that is about 29 GB an hour.

## Promoting the backup

This is worth building, and it is modest work because flows need no promotion. Promoting moves only three things: the PostgreSQL writer, the web address and the background worker.

vakr already has this with `vakr node promote` and `vakr node demote`. flo should use the same words and rules:

| Command | Use |
| --- | --- |
| `flo node status` | Show each node’s role, delay and queue |
| `flo node switch` | Planned swap. Waits until both copies match, then swaps |
| `flo node promote` | The primary is gone. Warns which recent edits may be lost |
| `flo node demote` | An old primary returns as the backup and copies the settings again |
| `flo node drain` | Stop announcing, finish receiving, then patch with little or no loss |

**Keep promotion manual with two VMs.** From the backup, a broken link looks the same as a dead primary. If it promoted itself, both could accept edits. Flow collection still moves by itself through BGP, so nobody is woken only to keep flows arriving.

## Roadmap: pattern C, and what to change in it

- **Let each collector write to its own database copy.** ClickHouse accepts writes on any replica and copies them to the others. Sending everything to one primary adds a failure point and extra traffic without a benefit.
- **Announce the address equally from all three.** Each router then uses its nearest collector. flo decides whether to count a record from that record alone, so the collectors do not need to agree with each other.
- **Run Keeper on all three.** One node can fail. With two gone, the last copy can be read but not written, and the spool fills.
- **PostgreSQL still has one writer.** Automatic failover needs a manager such as Patroni, with its own coordinator. This is the hardest part to run.
- **Use separate physical hosts, disks and preferably data centers.** Three VMs on one storage array fail together.

## Roadmap: between B and C

Two full VMs plus a very small third one (about 2 vCPU and 4 GB, on another host) that only votes. This makes ClickHouse’s own replication and automatic promotion safe without a third copy of the data. It is a reasonable later step if manual promotion proves too slow.

If both VMs share one data center network, a shared address with VRRP is simpler than BGP. It does not work across data centers without stretching that network.

## What to build into pattern A now

These cost little now and are expensive to add later:

1. The service address.
2. A spool that can deliver to more than one database.
3. A batch identifier, and the name of the collector on every record.
4. A health check that can withdraw the route.
5. A node role in the settings, even when there is one node.

## Test before relying on it

In a lab, stop the primary’s collector, its database, its network and then the whole VM, one at a time under load. Count the records sent and stored each time. Repeat for the return to normal.
