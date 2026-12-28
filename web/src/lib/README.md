# The shared parts of the web pages

Look here before you write a helper. The page `/parts` shows each part with data of the mock API: `make mock`, then
`npm --prefix web run dev`, then <http://127.0.0.1:5173/parts>. Its source is the example for each part.

## A page

- `+page.ts` says what stands around it: `load = () => ({ selection: true })` for the search box, the period and the slider.
  `frame: false` takes the header away, and `open: true` lets in people who are not signed in.
- **The selection lives in the address of the page.** Read and change it through `focus` (`state/focus.svelte.ts`). A link to
  another page is `focus.href('/dashboards')`, so that the selection goes along.
- A choice of how to draw, such as two charts, is an option in the address: `focus.option('split')`, `focus.setOption(...)`.

```svelte
<script lang="ts">
	const question = $derived(
		chart({ kind: 'ranking', group_by: ['near.site'], limit: 10 }, 'near.site')
	);
	const sites = useAnswer(() => question);
</script>

<Partial info={sites.data?.info} />
<div class="grid">
	<Panel
		title="Busiest sites"
		span={5}
		ask={sites}
		{question}
		empty={(a) => a.rows.length === 0}
		table={(a) => ofRanking(a, 'Site')}
	>
		{#snippet children(a)}
			<RankBars
				rows={ranked(a)}
				rest={restWords(a)}
				picked={focus.picked('site')}
				onpick={(id, name, add) => focus.toggle('site', id, name, add)}
				href={(id) => linkOf('site', id)}
			/>
		{/snippet}
	</Panel>
</div>
```

The second argument of `chart` is the field that the chart itself is about. The chart then keeps all its rows after a click, and dims
those that are not chosen. What was excluded, such as `-app:backup`, is out of every chart.

## The parts

| Folder                                                     | Holds                                                                                                                                                                     |
| ---------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `ask/`                                                     | `useAnswer` for `POST /query`, `useGet` for any other route, `exportAll`, live updates                                                                                    |
| `api/`                                                     | `api` and `answer` for each route, and `parse.ts` for the terms of a stored search text                                                                                   |
| `state/`                                                   | `focus`, `session` (who is signed in, `session.may('operator')`), `notices.say(...)`, names of IDs                                                                        |
| `frame/`                                                   | `Panel` with its five states and its menu, `Partial`, `Pop` (a button with a small panel), `Said`, `Waiting`. `pages.ts` lists the pages of the header                    |
| `charts/`                                                  | `FlowChart` with `Readout`, `RankBars`, `Changed`, `Started`, `Circuit`, `HeatTable`, `Waffle`, `Sankey`, `SiteMap`, `SmallLine`, `TimeSlider`                            |
| `explore/`                                                 | The panels of Explore: `RankPanel`, `ConversationsPanel`, `RecordsPanel` and others, and `narrow`, which a click uses                                                     |
| `entity/`                                                  | The pages of a host, a server, an application, a router, an interface and a site. `open.ts` has `pageOf`, `pageAt` and `toHost`: from a name to its page, with the period |
| `help/`                                                    | The help of each page (`texts.ts`), the note of the demo, and links to the other tools                                                                                    |
| `wall/`                                                    | A dashboard that fills a screen                                                                                                                                           |
| `charts/graph/`                                            | The graph of hosts, the only chart that loads ECharts (D-46). `place.ts` keeps each host where it was                                                                     |
| `charts/series.ts`                                         | From an answer to what a chart draws: `seriesOf`, `ranked`, `grid`. `sankey.ts` has `flowsOf`, `map.ts` `mapSites`, `change.ts` `changeOf`                                |
| `table/`                                                   | `DataTable` for every list. `numbers.ts` makes the numbers behind a chart: `ofRanking`, `ofSeries`, `ofGrid`                                                              |
| `forms/`                                                   | `Field`, `Check`, `Buttons`, `Dialog`, and `Wrong`, which puts each mistake of the API beside its field. `file.ts` reads a chosen file                                    |
| `format.ts`, `time.ts`, `csv.ts`, `links.ts`, `picture.ts` | Numbers, times in the zone of flo, files, the page of a thing, a picture of a panel                                                                                       |

A panel with a form has no `table`, and then no button for it.

**A panel that another route than `/query` answers** has a `pin`: the route, and what it was asked. Its menu then keeps the
numbers in an investigation, as that of a chart does.

**To add an entry to the menu of every panel,** such as "Add to dashboard", push it to `ACTIONS` in `frame/actions.ts`.

## What must hold

- **null is no data, and it is never 0.** `undefined` is a direction that nobody asked for. `whole(row)` adds in and out, and gives
  null when one of them is not known. Never write `row.in ?? 0` for a figure on the page.
- **What has no row in a ranking** is `restOf(answer)`, and `restWords(answer)` in words.
- **Different hosts are never added up:** one host can stand on both sides. With the measure `hosts`, ask about one direction. A
  time chart then has the total and no bands, and `whole(row, measure)` gives null for two directions.
- **A point of a series begins at `series.time(i)`.** Never add up steps: when the clocks change, a day has 23 or 25 hours.
- **An hour or a weekday without a row is not 0.** `grid` gives null, unless the period has that hour and is complete.
- **A cell that a silent router could have filled is not 0.** `grid` gives null there (`charts/known.ts`). Give it the answer of
  `useAnswer` as it is: its `asked` says the view, and so which router counted. When 99% or more is covered, it gives `undefined`
  for a cell that names no silent site or router: "none seen", and no hatch.
- **A change is not sure when less than 99% of one of the two periods is covered** (D-61). Give `Changed` both: `info={a.info}
before={a.before}`. `unsure(...)` says why, and `sure(...)` how much there is.
- **An old answer stays while the next one loads,** so the question of now is not that of the numbers. `answer.asked` is.
- **No address of a host stands in the address of a page.** `state/own.ts` keeps it in the tab, and Share sends it. A link to
  `/hosts/<address>` works too: `entity/Arrive.svelte` puts a key in the place of the address.
- **Color belongs to the application.** Bands of sites or routers take the two neutrals in turn. A page names a slot (`var(--app-1)`), never a color. `scripts/colors.js` makes `charts.css`.
- **No `style="..."`:** the content policy refuses it. Use a class, or `style:width={...}`.
- **A button that reaches its end is `aria-disabled`,** and its click does nothing. `disabled` would take the keyboard focus away.
- **A finger reads the time chart.** It has no hover, so it neither zooms nor narrows there: the slider and the key do.
- A chart stands on `--surface`. What a finger touches is `max(..., var(--touch))` high.
