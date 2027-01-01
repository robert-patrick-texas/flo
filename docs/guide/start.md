# First steps

**Sign in as an admin and open Welcome.** It says what is set up, and what comes next. Admins
find it in the account menu too.

![The page Welcome of an empty flo](pictures/welcome.png)

## Try it with the demo

No router sends flows yet? See flo at work with a network that nobody has:

```
sudo flo demo
```

This takes some minutes. Then every page shows a company with 40 sites and ten days of traffic, and new
traffic comes each minute. The header says **Demo network** all the time.

**It needs 3 GB on the disk of the flow database,** and about 1 GB of it stays in use. It stops a
little before the flows reach [their limit on that disk](admin.md#the-space-for-the-flows), and then its oldest days go. So your own flows keep their days.

Things to find in it:

| Look for | Where |
|---|---|
| A person at S03 who sends far too much to a cloud every third day | Explore, with `S03` over 7 days |
| Backups that run at night, one site after the other | Explore, with `app:backup` |
| A router that was silent, and the gap that it left | Data quality |
| A scan: `pc-s12-009` at S12 tries over 200 hosts in an hour, and almost none answers | Insight, Security, Unusual traffic, in the column Answered. It does so every third hour, so the number of hosts is usual for it. Then Explore, with `198.18.12.18` |
| A copy to S27 that never ends, and nearly fills its circuit | The wall Network today, and Alerts |
| A site, S20, that gets more traffic each working day | Explore, with `S20` over 7 days |
| Two computers at S17 and S31 that talk by a port that nobody else uses | Insight, Security, on a working day |
| A host at S08 that calls an address on the threat list, and the firewall stops it | Alerts, as an operator or admin |
| A new place on the Internet, which only a server at S05 asks, from the ninth day on | Insight, Security, New destinations. Then Explore, with `203.0.113.248` |

**Everybody who uses flo sees the demo until you turn it off,** or until an [update of flo](../operations/update.md) does. Your own flows are stored all the
time. To see your own network again, press the button on Welcome, or run:

```
sudo flo demo off
sudo flo demo remove    # takes it from the disk too
```

**After a pause, the demo makes the traffic since then first.** That takes some minutes, and the newest hours
come last. It never makes more than ten days.

**The page Capacity gives no forecast at first.** It needs ten working days of traffic, and the demo begins with
eight at most. After some more days the forecast is there.

**What you change in the demo stays in the demo,** and counts for the traffic after it. It goes when you remove the
demo. So turn the demo off before you add your own sites and routers. The demo takes no imports, asks no other
system, and makes no export files.

## Set up your own network

Do these in their order. Each is a step on Welcome.

1. **Sites.** Import a CSV, or connect hirdir. [Admin](admin.md) says how.
2. **Address ranges.** They tell flo where each address is. Without them, traffic belongs to no site.
3. **Routers.** Let two routers send flows to this server. They appear under **Admin, Routers** as
   waiting. Accept them there.
4. **Roles of the interfaces.** A role says where traffic enters. flo counts a flow there, and only
   there, so nothing counts twice.
5. **Flows.** After some minutes the first chart is there. Open [Data quality](quality.md) before you
   believe it.

The rest makes flo say more: people, organizations, circuits with their rates, alert rules, and links to
vakr, hirdir and sunstone.
