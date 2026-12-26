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
				picked={focus.picked('site')}
				onpick={(id, name, add) => focus.toggle('site', id, name, add)}
				href={(id) => linkOf('site', id)}
			/>
		{/snippet}
	</Panel>
</div>
```

The second argument of `chart` is the field that the chart itself is about. The chart then keeps all its rows after a click, and dims
those that are not chosen.

## The parts

| Folder                                                     | Holds                                                                                                                                                  |
| ---------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `ask/`                                                     | `useAnswer` for `POST /query`, `useGet` for any other route, `exportAll`, live updates                                                                 |
| `state/`                                                   | `focus`, `session` (who is signed in, `session.may('operator')`), `notices.say(...)`, names of IDs                                                     |
| `frame/`                                                   | `Panel` with its five states and its menu, `Partial`, `Pop` (a button with a small panel), `Said`, `Waiting`. `pages.ts` lists the pages of the header |
| `charts/`                                                  | `FlowChart` with `Readout`, `RankBars`, `Changed`, `Started`, `Circuit`, `HeatTable`, `Waffle`, `Sankey`, `SiteMap`, `SmallLine`, `TimeSlider`         |
| `charts/series.ts`                                         | From an answer to what a chart draws: `seriesOf`, `ranked`, `grid`. `sankey.ts` has `flowsOf`                                                          |
| `table/`                                                   | `DataTable` for every list. `numbers.ts` makes the numbers behind a chart: `ofRanking`, `ofSeries`, `ofGrid`                                           |
| `forms/`                                                   | `Field`, `Check`, `Buttons`, `Dialog`, and `Wrong`, which puts each mistake of the API beside its field                                                |
| `format.ts`, `time.ts`, `csv.ts`, `links.ts`, `picture.ts` | Numbers, times in the zone of flo, files, the page of a thing, a picture of a panel                                                                    |

**To add an entry to the menu of every panel,** such as "Add to dashboard", push it to `ACTIONS` in `frame/actions.ts`.

## What must hold

- **null is no data, and it is never 0.** `undefined` is a direction that nobody asked for. `whole(row)` adds in and out, and gives
  null when one of them is not known. Never write `row.in ?? 0` for a figure on the page.
- **A change is sure only when both periods are complete.** Give `Changed` its `unsure={unsure(a.info, a.before)}`.
- **No address of a host stands in the address of a page.** `state/own.ts` keeps it in the tab, and Share sends it.
- **Color belongs to the application.** A page names a slot (`var(--app-1)`), never a color. `scripts/colors.js` makes `charts.css`.
- **No `style="..."`:** the content policy refuses it. Use a class, or `style:width={...}`.
- A chart stands on `--surface`. What a finger touches is `max(..., var(--touch))` high.
