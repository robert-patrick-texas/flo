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
	import Sankey from '#lib/charts/Sankey.svelte';
	import { grid, restWords, seriesOf } from '#lib/charts/series.ts';
	import SiteMap from '#lib/charts/SiteMap.svelte';
	import Waffle from '#lib/charts/Waffle.svelte';
	import { DENSE, headsOf, NARROW, sharesOf, streamsOf, trafficOf } from '#lib/dashboards/draw.ts';
	import { fieldName, isClock, type Look } from '#lib/dashboards/looks.ts';
	import NumberView from '#lib/dashboards/NumberView.svelte';
	import { numbersOf } from '#lib/dashboards/numbers.ts';
	import { rowsOf } from '#lib/dashboards/panels.ts';
	import { plural, words } from '#lib/format.ts';
	import Said from '#lib/frame/Said.svelte';
	import { gapWords, troubleOf } from '#lib/frame/states.ts';
	import Waiting from '#lib/frame/Waiting.svelte';
	import { linkOf } from '#lib/links.ts';
	import { plain } from '#lib/state/terms.ts';
	import NumbersTable from '#lib/table/NumbersTable.svelte';
	import Matrix from '../insight/relationships/Matrix.svelte';
	import { square } from '../insight/relationships/matrix.ts';
	import { answerOf, partsOf, type Pin } from './pins.ts';

	let { pin, look }: { pin: Pin; look: Look } = $props();
	const MOST_SITES = 1000;
	let at = $state<number | null>(null);
	let over = $state<string | null>(null);
	const direction = $derived((pin.ask as { direction?: 'both' | 'in' | 'out' }).direction);
	const a = $derived(onlyAsked(answerOf(pin), direction));
	const page = $derived(partsOf(pin.page));
	const mode = $derived(page.total ? ('total' as const) : (direction ?? 'both'));
	const fields = $derived(a.columns);
	const rows = $derived(look.kind === 'ranking' ? rowsOf(a) : []);
	const series = $derived(look.id === 'area' ? seriesOf(a) : null);
	const link = (field: string | undefined) => (id: string) => linkOf(field ?? '', id);
	const href = $derived(fields.length === 1 ? link(fields[0]) : undefined);
	const cells = $derived(look.id === 'heatmap' ? grid(a) : null);
	let width = $state(900);
	const from = $derived(width < NARROW && fields.length > 2 ? 1 : 0);
	const flows = $derived(look.id === 'sankey' ? streamsOf(a, from) : null);
	const places = useGet(
		() => ['sites', 'all'],
		(signal) => api.GET('/sites', { params: { query: { limit: MOST_SITES } }, signal }),
		() => look.id === 'map'
	);
	/** Nobody knew these sites when the chart was pinned, so nothing is known of their traffic then. */
	const later = $derived(
		new Set(
			(places.data?.items ?? [])
				.filter((s) => Date.parse(s.created_at) > Date.parse(pin.at))
				.map((s) => s.id)
		)
	);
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
	<Readout {series} {at} {mode} bind:over />
	<FlowChart
		{series}
		{mode}
		split={'split' in page.options}
		bind:at
		bind:over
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
	<Waffle parts={sharesOf(a, rows)} measure={a.measure} />
{:else if look.id === 'map'}
	{#if places.error}
		<Said trouble={troubleOf(places.error)} again={() => void places.refetch()} />
	{:else if !places.data}<Waiting height={420} />
	{:else}<SiteMap
			sites={mapSites(places.data.items, trafficOf(a, later))}
			measure={a.measure}
		/>{/if}
{:else if cells && fields[0]?.startsWith('src.')}
	<Matrix
		caption={pin.title}
		grid={square(a, page.options['order'] === 'name' ? 'name' : 'volume')}
		measure={a.measure}
		byRow={page.options['color'] === 'row'}
		field={plain(fields[0])}
	/>
{:else if cells}
	<HeatTable
		caption={pin.title}
		rowHead={cells.cols.length > DENSE ? '' : fieldName(fields[0] ?? '')}
		dense={cells.cols.length > DENSE}
		even={fields.every(isClock)}
		rows={headsOf(cells.rows, link(fields[0]))}
		cols={headsOf(cells.cols, link(fields[1]))}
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
