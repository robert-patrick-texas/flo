# Asking about flows

Every chart, table and command sends one `Query` to `POST /api/v1/query` and gets one `Answer`
([`openapi/query.yaml`](openapi/query.yaml)). This page says what the words mean. The code that
answers is `internal/query`.

## Which flows

- **`view: counted`** reads the records that count (`mark` 1). Totals of the enterprise come from here only.
- **`view: interface`** reads every record that the chosen routers or interfaces sent, counted or not.
  It needs a term for `router`, `interface`, `circuit` or `role`.
- **`view: outside`** reads the records seen outside the firewall (`mark` 3). Addresses are translated there.

An answer never mixes two views.

## Near, far, in and out

Each flow has a **near** end, the one that the selection is about, and a **far** end. **Out** means that the
source is near. **In** means that the destination is near.

| Selection | Near end |
|---|---|
| Names a site, region or kind of site without an end | The end in that place |
| Else names a host or address, else a label, else an organization, else a range | The end that matches |
| Names `near.` or `far.` | As it says |
| Nothing | The end with the higher rank: field site, then data center or gateway, then an enterprise address with no known site, then outside |

- **Both ends match, or both have the same rank:** the flow shows once, as **out** of its sender.
- So with nothing selected, every counted flow has a direction, and in and out add up to the true total.
- The other kinds of terms then only narrow: a label beside a site keeps the flows with that label at either end.
- **`group` always describes the far end.**
- **For `view: interface`,** in is what arrives on the chosen interfaces, and out is what leaves by them. A
  router stands for its interfaces with the role `wan`; without one, for those with `outside`; then `firewall`;
  then `router`. So traffic between two routers of one site is not counted twice. Several routers in a row are
  joined from the records: each direction of a conversation once, from the router that saw the most of it.

## The selection

`selection` is a list of terms. **Values of one term widen it. Several terms narrow it.** Each chip on a page is one
term. `search` holds typed text, and means the same as the terms that `POST /search/parse` makes of it.

## Fields

*Ends* means that the field belongs to an end: `near.site`, `far.site`, `src.site`, `dst.site`. Without an end it
means either one in a term, and the near one in `group_by`. *Records* means that no summary has the field: the answer
comes from the flow records, and reaches back only as far as they are kept.

| Field | Value | Ends | Records | Meaning |
|---|---|---|---|---|
| `site` | ID | yes | | Site as it was when the flow arrived. 1 is outside, 2 not known, 3 none |
| `region` | ID | yes | | Region of the site now |
| `site_kind` | `field`, `data-center`, `gateway` | yes | | |
| `label` | ID | yes | | Label of the range now. 0: none |
| `organization` | ID | yes | | Organization of the range now. A term includes its children. 0: none |
| `range` | Number | yes | | The smallest known range, or a provider's list |
| `scope` | `private`, `internet` and so on | yes | | |
| `class` | `extranet`, `threat` and so on | yes | | In a term: has it. In `group_by`: the first that matches |
| `provider` | Number | yes | | A published address list. 0: none |
| `group` | ID | | | Traffic group of the far end. In `group_by` each flow is in one: the first by the order of the groups, or 0, not grouped |
| `as` | AS number | yes | | Of an outside address |
| `host` | Address | yes | yes | One address. For busy enterprise hosts, `host_5m` answers |
| `address` | Address, prefix or host name | yes | yes | Only in a term. A prefix that is a known range needs no records |
| `port` | Number | yes | yes | |
| `app` | ID | | | Application category. 1 is Unclassified |
| `tag` | ID | | yes | A flow can have several, so rows can add up to more than the total |
| `initiator` | `near`, `far`, `unknown` | | | Who started the conversation |
| `protocol` | Number | | yes | |
| `service` | `tcp/443` | | yes | Protocol and port of the side that did not start it |
| `dscp` | Number | | | |
| `router_app` | Text | | yes | Application that the router named |
| `vrf` | Number | | yes | |
| `router` | ID | | | In `counted`: the router that counted it, from the records |
| `interface` | ID | | | An interface keeps its ID when its index changes |
| `role` | `wan`, `hosts` and so on | | | Of the interface |
| `circuit` | ID | | | Its interface |
| `carrier` | Text | | | Of the circuit |
| `data_center` | Site ID | | yes | The data center or gateway at the far end, or the one that the traffic crossed |
| `conversation` | Two addresses | | yes | Only in `group_by` |
| `hour` | 0 to 23 | | | In the time zone of flo |
| `weekday` | 1 to 7, Monday first | | | |
| `bytes`, `packets`, `seconds` | Number | | yes | Only in a term, with `over` or `under`: of one record |

`internal/model/fields.go` has the same list for programs. A test keeps the two equal.

## Which table

The query layer chooses, and `info.resolution` says what it read. The first one that holds every field wins:

| Table | Holds |
|---|---|
| `site_pair` | site, region, kind of site, app, initiator |
| `outside` | the same with provider and AS number, for traffic with an end outside |
| `range_pair` | all of these but AS number, and range, label, organization, group, scope, class |
| `interface` | router, interface, role, circuit, carrier, app, dscp |
| `host_5m` | host as a near end, with site. Only without an application |
| `flow` | everything |

A period that does not begin or end at a step of its table takes its ends from a finer table that is still kept. When
there is none, flo reads whole steps, and `info.from` and `info.to` say which period it read. So a total is never of
another period than the one it names.

Minutes for a period up to 6 hours, 5 minutes up to 3 days, hours beyond that, or the next one that is still kept. A
range that is newer than a part of the period is answered from the records for that part, or from the range around it, and
`info.coverage.notes` says so.

## Numbers

- `rows` and `rest` add up to `total`, but for `tag`, and for `hosts`: different hosts cannot be added.
- A rate is over `info.seconds`, the time that had data. A gap never lowers it.
- A point without data is null. `covered` gives the coverage of each point.
- **Coverage** of `counted` comes from `coverage_1m`: for the sites that are near, in the directions that the question
  asks for, each minute weighs the same. With no site selected: all sites that have a counting router. For `interface` and
  `outside` it comes from `router_1m`, for the routers that the question reads. The status is `complete` from 0.9995 on.
- `hosts` counts the different hosts at the other end of each row. With `group_by: ["near.host"]` and `limit: 1`,
  `rest.count` plus 1 is the number of active hosts.
- `change` compares in and out together with the other period. `change_percent` leaves out rows that were below `minimum`.

## The search box

Words are joined by "and". Upper and lower case are the same.

| Type | Means |
|---|---|
| `192.0.2.77`, `192.0.2.0/24`, `2001:db8:42::/48` | That address or range, at either end |
| `s01-ws-149` | A host name, or a word that starts one. Then a site, router, label or application with this name |
| `S01`, `site:S01`, `site:S01,S02` | A site, or one of two |
| `far.site:DC1` | The far end is there |
| `region:west` `router:s01-wan-r01` `interface:s01-wan-r01:Te0/0/0` `circuit:"S01 main"` | By name. Quotes hold a name with spaces |
| `label:contractors` `org:ops-field` `group:internet-business` `app:voice-and-video` `tag:teams-unmarked` `provider:microsoft-365` | By slug: small letters, and a dash for all else |
| `port 445`, `port:445`, `tcp/443`, `udp`, `dscp:46`, `as:64500` | |
| `threat`, `watched`, `extranet`, `internal`, `internet` | A class. The first two need an operator |
| `started:here`, `started:there` | Who started it, seen from the near end |
| `>1GB`, `<10KB`, `>1h`, `<5s` | Size or duration of one record. 1 GB is 1,000,000,000 bytes |
| `-app:backup`, `-S01` | Not |
| `192.0.2.111 <-> 198.51.100.14` | Only traffic between the two |

A thing that is disabled is not found by its name. A query that still names it by its ID, such as a panel of a
dashboard, is refused with 422 and the code `disabled`: the page says so, and never shows a zero.

A word that means nothing is a mistake with its place in the text. It is never left out without a word.
