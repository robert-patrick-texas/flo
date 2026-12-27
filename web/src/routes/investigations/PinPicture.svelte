<script lang="ts">
	/**
	 * Draws the kept answer of a pin, with the charts of every other page. Nothing in it narrows anything: the numbers are those of
	 * that time, and the page has no selection.
	 */
	import { api } from '#lib/api/client.ts';
	import { onlyAsked, useGet } from '#lib/ask/ask.ts';
	import Changed from '#lib/charts/Changed.svelte';
	import FlowChart from '#lib/charts/FlowChart.svelte';
	import HeatTable from '#lib/charts/HeatTable.svelte';
	import { mapSites } from '#lib/charts/map.ts';
	import RankBars from '#lib/charts/RankBars.svelte';
	import Readout from '#lib/charts/Readout.svelte';
	import { flowsOf } from '#lib/charts/sankey.ts';
	import Sankey from '#lib/charts/Sankey.svelte';
	import { grid, idOf, PLAIN, restOf, restWords, seriesOf, short } from '#lib/charts/series.ts';
	import SiteMap from '#lib/charts/SiteMap.svelte';
	import Waffle from '#lib/charts/Waffle.svelte';
	import { fieldName, type Look } from '#lib/dashboards/looks.ts';
	import NumberView from '#lib/dashboards/NumberView.svelte';
	import { numbersOf } from '#lib/dashboards/numbers.ts';
	import { rowsOf } from '#lib/dashboards/panels.ts';
	import { plural, whole, words } from '#lib/format.ts';
	import Said from '#lib/frame/Said.svelte';
	import { gapWords, troubleOf } from '#lib/frame/states.ts';
	import Waiting from '#lib/frame/Waiting.svelte';
	import { linkOf } from '#lib/links.ts';
	import NumbersTable from '#lib/table/NumbersTable.svelte';
	import { answerOf, partsOf, type Pin } from './pins.ts';

	let { pin, look }: { pin: Pin; look: Look } = $props();
	/** More columns than this have no room for figures. */
	const DENSE = 12;
	const MOST_SITES = 1000;
	let at = $state<number | null>(null);
	const direction = $derived((pin.ask as { direction?: 'both' | 'in' | 'out' }).direction);
	const a = $derived(onlyAsked(answerOf(pin), direction));
	const page = $derived(partsOf(pin.page));
	const mode = $derived(page.total ? ('total' as const) : (direction ?? 'both'));
	const fields = $derived(a.columns);
	const rows = $derived(look.kind === 'ranking' ? rowsOf(a) : []);
	const series = $derived(look.id === 'area' ? seriesOf(a) : null);
	const href = $derived(
		fields.length === 1 ? (id: string) => linkOf(fields[0] ?? '', id) : undefined
	);
	const parts = $derived.by(() => {
		const rest = restOf(a);
		return [...rows, ...(rest ? [rest] : [])].map((r) => ({
			id: r.id,
			name: r.name,
			value: whole(r, a.measure)
		}));
	});
	const cells = $derived(look.id === 'heatmap' ? grid(a) : null);
	const heads = (keys: readonly { id: string; name: string; rest?: boolean }[], field: string) =>
		keys.map((k) => ({
			id: idOf(k),
			name: k.name,
			short: short(k.name),
			href: k.rest ? undefined : linkOf(field, k.id)
		}));
	/** A small screen has room for two columns of streams: the last ones, as on a dashboard. The table has them all. */
	const NARROW = 560;
	let width = $state(900);
	const from = $derived(width < NARROW && fields.length > 2 ? 1 : 0);
	const flows = $derived.by(() => {
		if (look.id !== 'sankey') return null;
		const app = fields.slice(from).indexOf('app');
		const f = flowsOf(
			fields.slice(from + 1).map((_, i) => grid(a, from + i, from + i + 1)),
			app
		);
		// Without an application nothing has a color of its own.
		return app < 0 ? { ...f, links: f.links.map((l) => ({ ...l, slot: PLAIN })) } : f;
	});
	const places = useGet(
		() => ['sites', 'all'],
		(signal) => api.GET('/sites', { params: { query: { limit: MOST_SITES } }, signal }),
		() => look.id === 'map'
	);
	/** A site without a row sent nothing. That is only known when no row was cut and no data is missing. */
	const without = $derived(a.rest.count === 0 && a.info.coverage.status === 'complete' ? 0 : null);
	const values = $derived(new Map(a.rows.map((r) => [r.key[0]?.id ?? '', whole(r, a.measure)])));
	/** Nobody knew these sites when the chart was pinned, so nothing is known of their traffic then. */
	const later = $derived(
		new Set(
			(places.data?.items ?? [])
				.filter((s) => Date.parse(s.created_at) > Date.parse(pin.at))
				.map((s) => s.id)
		)
	);
	const value = (id: number): number | null => {
		const v = values.get(String(id));
		return v !== undefined ? v : later.has(id) ? null : without;
	};
	/** Why a ranking has no rows. What is missing is not nothing. */
	const nothing = $derived(
		a.rest.count > 0
			? `Nothing larger than ${words((pin.ask as { minimum?: number }).minimum ?? 0, 'bytes')}, in this period or the other one. ${plural(a.rest.count, 'smaller row')} left out.`
			: a.info.coverage.status === 'complete'
				? 'No traffic matched, in this period.'
				: a.info.coverage.status === 'none'
					? 'Nothing is known of this period.'
					: 'No traffic in the part of the period that is known.'
	);
</script>

{#if look.kind === 'ranking' && look.id !== 'count' && a.rows.length === 0}
	<Said {nothing} height={120} />
{:else if series}
	<Readout {series} {at} {mode} />
	<FlowChart
		{series}
		{mode}
		split={'split' in page.options}
		bind:at
		label={pin.title}
		height={320}
		gap={gapWords(a.info)}
	/>
{:else if look.visual === 'number'}
	<NumberView answer={{ ...a, asked: pin.ask } as typeof a} look={look.id} />
{:else if look.id === 'bars'}
	<RankBars {rows} measure={a.measure} rest={restWords(a)} {...href ? { href } : {}} />
{:else if look.id === 'changed'}
	<Changed
		{rows}
		measure={a.measure}
		info={a.info}
		before={a.before}
		most={rows.length}
		{...href ? { href } : {}}
	/>
{:else if look.id === 'waffle'}
	<Waffle {parts} measure={a.measure} />
{:else if look.id === 'map'}
	{#if places.error}
		<Said trouble={troubleOf(places.error)} again={() => void places.refetch()} />
	{:else if !places.data}<Waiting height={420} />
	{:else}<SiteMap sites={mapSites(places.data.items, value)} measure={a.measure} />{/if}
{:else if cells}
	<HeatTable
		caption={pin.title}
		rowHead={cells.cols.length > DENSE ? '' : fieldName(fields[0] ?? '')}
		dense={cells.cols.length > DENSE}
		rows={heads(cells.rows, fields[0] ?? '')}
		cols={heads(cells.cols, fields[1] ?? '')}
		value={cells.value}
		measure={a.measure}
	/>
{:else if flows}
	<div bind:clientWidth={width}>
		<Sankey
			{flows}
			label={pin.title}
			heads={fields.slice(from).map(fieldName)}
			measure={a.measure}
		/>
	</div>
{:else}<NumbersTable numbers={numbersOf(look, a)} caption={pin.title} />{/if}
