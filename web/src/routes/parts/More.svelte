<script lang="ts">
	/** The other parts: map, Sankey, heatmaps, squares, circuits, a list and a form. */
	import { api, type Schema } from '#lib/api/client.ts';
	import { chart, useAnswer, useGet, type Answer } from '#lib/ask/ask.ts';
	import Circuit from '#lib/charts/Circuit.svelte';
	import HeatTable from '#lib/charts/HeatTable.svelte';
	import { flowsOf } from '#lib/charts/sankey.ts';
	import Sankey from '#lib/charts/Sankey.svelte';
	import { grid, idOf, ranked, short, type Grid } from '#lib/charts/series.ts';
	import SiteMap from '#lib/charts/SiteMap.svelte';
	import Waffle from '#lib/charts/Waffle.svelte';
	import Buttons from '#lib/forms/Buttons.svelte';
	import Check from '#lib/forms/Check.svelte';
	import Dialog from '#lib/forms/Dialog.svelte';
	import Field from '#lib/forms/Field.svelte';
	import { sum } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import { linkOf } from '#lib/links.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import { ofGrid, ofRanking } from '#lib/table/numbers.ts';

	let { sites, phone }: { sites: Answer | undefined; phone: boolean } = $props();
	let ends = $state(8);
	let zoom = $state(1);
	let form = $state(false);
	let name = $state('');

	const places = useGet(
		() => ['sites', 'all'],
		(signal) => api.GET('/sites', { params: { query: { limit: 1000 } }, signal })
	);
	const every = useAnswer(() =>
		chart({ kind: 'ranking', group_by: ['near.site'], limit: 500 }, 'near.site')
	);
	const value = $derived(
		new Map(every.data?.rows.map((r) => [r.key[0]?.id ?? '', sum([r.in, r.out])]))
	);
	const near = useAnswer(() =>
		chart({ kind: 'cross', group_by: ['near.region', 'app'], limit: 8 })
	);
	const farAsked = $derived(chart({ kind: 'cross', group_by: ['app', 'far.site'], limit: ends }));
	const far = useAnswer(() => farAsked);
	const heads = (keys: Grid['rows'], field?: string) =>
		keys.map((k) => ({
			id: idOf(k),
			name: k.name,
			short: short(k.name),
			href: field ? linkOf(field, k.id) : undefined
		}));
	/** The lines of the map: from each site by the data center on its way. */
	const hubs = useAnswer(() =>
		chart({
			kind: 'ranking',
			view: 'interface',
			group_by: ['near.site', 'data_center'],
			limit: 300
		})
	);
	const lines = $derived(
		hubs.data?.rows.map((r) => ({
			from: r.key[0]?.id ?? '',
			to: r.key[1]?.id ?? '',
			value: (r.in ?? 0) + (r.out ?? 0)
		})) ?? []
	);
	const kindsAsked = $derived(chart({ kind: 'ranking', group_by: ['far.site_kind'], limit: 4 }));
	const kinds = useAnswer(() => kindsAsked);
	const hoursAsked = $derived(chart({ kind: 'cross', group_by: ['weekday', 'hour'], limit: 24 }));
	const hours = useAnswer(() => hoursAsked);
	const flows = $derived.by(() => {
		if (!far.data) return null;
		const right = grid(far.data);
		return phone || !near.data ? flowsOf([right], 0) : flowsOf([grid(near.data), right], 1);
	});
	type Site = Schema['Site'];
	const cols: Col<Site>[] = [
		{
			id: 'code',
			name: 'Site',
			text: (s) => s.code,
			sort: (s) => s.code,
			href: (s) => linkOf('site', String(s.id))
		},
		{ id: 'name', name: 'Name', text: (s) => s.name, sort: (s) => s.name },
		{ id: 'kind', name: 'Kind', text: (s) => s.kind, minor: true },
		{
			id: 'routers',
			name: 'Routers',
			text: (s) => String(s.routers),
			sort: (s) => s.routers,
			right: true
		}
	];
</script>

<Panel
	title="Sites and data centers"
	span={7}
	height={500}
	ask={places}
	steps={[1, 1.5, 2.25, 3.4, 5]}
	bind:step={zoom}
	stepNames={['Zoom out', 'Zoom in']}
	table={(p) => ({
		columns: [{ name: 'Site' }, { name: 'Traffic', measure: 'bits_per_second' }],
		rows: p.items.map((s) => ({ cells: [s.code, value.get(String(s.id)) ?? null] }))
	})}
>
	{#snippet children(p)}
		<SiteMap
			sites={p.items.map((s) => ({
				id: String(s.id),
				name: s.code,
				detail: s.name,
				kind: s.kind,
				internet: s.kind === 'gateway',
				longitude: s.longitude,
				latitude: s.latitude,
				value: value.get(String(s.id)) ?? null
			}))}
			picked={focus.picked('near.site')}
			{lines}
			bind:zoom
			onpick={(id, n, add) => focus.toggle('near.site', id, n, add)}
		/>
	{/snippet}
</Panel>
<Panel
	title="Who talks to what"
	span={8}
	height={500}
	ask={far}
	question={farAsked}
	steps={[4, 6, 8, 12]}
	bind:step={ends}
	empty={(a) => a.rows.length === 0}
	table={(a) => ofGrid(grid(a), 'Application')}
>
	{#if flows}
		<Sankey
			{flows}
			label="Who talks to what"
			heads={phone ? ['Application', 'Other end'] : ['Region', 'Application', 'Other end']}
			height={phone ? 440 : 492}
			picked={focus.picked('app').map((id) => `${phone ? 0 : 1}:${id}`)}
			onpick={(ids) => {
				const app = ids.find((i) => i.startsWith(phone ? '0:' : '1:'));
				if (app) focus.toggle('app', app.slice(2));
			}}
		/>
	{/if}
</Panel>
<div class="stack">
	<Panel
		title="Where the other end is"
		ask={kinds}
		question={kindsAsked}
		empty={(a) => a.rows.length === 0}
		table={(a) => ofRanking(a, 'Other end')}
	>
		{#snippet children(a)}<Waffle
				parts={ranked(a).map((r) => ({ id: r.id, name: r.name, value: sum([r.in, r.out]) }))}
			/>{/snippet}
	</Panel>
	<Panel
		title="By hour and weekday"
		ask={hours}
		question={hoursAsked}
		table={(a) => ofGrid(grid(a), 'Weekday')}
	>
		{#snippet children(a)}
			{const g = $derived(grid(a))}
			<HeatTable
				dense
				caption="Average rate by hour and weekday"
				rows={heads(g.rows)}
				cols={heads(g.cols)}
				value={g.value.map((row, i) => row.map((v, k) => (i === 1 && k === 3 ? null : v)))}
			/>
		{/snippet}
	</Panel>
</div>
<Panel
	title="Networks by application"
	span={8}
	ask={far}
	question={farAsked}
	empty={(a) => a.rows.length === 0}
	table={(a) => ofGrid(grid(a, 1, 0), 'Other end')}
>
	{#snippet children(a)}
		{const g = $derived(grid(a, 1, 0))}
		<HeatTable
			caption="Average rate of each other end by application"
			rowHead="Other end"
			rows={heads(g.rows, 'far.site')}
			cols={heads(g.cols)}
			value={g.value}
			picked={focus.picked('app')}
			onpick={(_, app) => focus.toggle('app', app)}
		/>
	{/snippet}
</Panel>
<Panel title="Circuits" span={12} ask={places} table={() => ({ columns: [], rows: [] })}>
	<Circuit
		name="s14-wan-r01 Te0/0/0"
		href="/interfaces/501"
		detail="Main, 1.00 Gbps"
		rate={1e9}
		in={{ p95: 7.96e8, peak: 9.6e8 }}
		out={{ p95: 2.1e8, peak: 4e8 }}
		full="Over 80% for 40 minutes"
	/>
	<Circuit
		name="s14-wan-r02 Te0/0/0"
		detail="Backup, 500 Mbps"
		rate={5e8}
		in={{ p95: 1e8, peak: null }}
		out={{ p95: null, peak: null }}
		full="Never over 80%"
	/>
	<Circuit
		name="s14-wan-r03 Te0/0/0"
		rate={null}
		in={{ p95: 1e8, peak: 2e8 }}
		out={{ p95: 3e7, peak: 4e7 }}
	/>
</Panel>
{#if sites && places.data}
	<Panel title="A list" span={12} ask={places} table={() => ({ columns: [], rows: [] })}>
		{#snippet tools()}<button class="control" onclick={() => (form = true)}>
				Add a site
			</button>{/snippet}
		{#snippet children(p)}<DataTable
				caption="Sites"
				{cols}
				rows={p.items}
				key={(s) => String(s.id)}
				height={320}
				order="code"
			/>{/snippet}
	</Panel>
{/if}
{#if form}
	<Dialog title="Add a site" onclose={() => (form = false)}>
		<form onsubmit={(e) => (e.preventDefault(), (form = false))}>
			<Field label="Name" required bind:value={name} help="As people say it" />
			<Field label="Code" error="S01 is used by another site." value="S01" required />
			<Field
				label="Kind"
				value="field"
				options={[
					{ value: 'field', name: 'Field site' },
					{ value: 'gateway', name: 'Gateway' }
				]}
			/>
			<Field label="Note" rows={3} />
			<Check label="In use" checked help="A site that is not in use keeps its history." />
			<Buttons main="Save" oncancel={() => (form = false)} />
		</form>
	</Dialog>
{/if}

<style>
	form {
		display: grid;
		gap: 16px;
	}
</style>
