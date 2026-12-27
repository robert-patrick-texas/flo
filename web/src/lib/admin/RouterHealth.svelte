<script lang="ts">
	/** Is every router still sending? Those that are not stand on top, whatever else the table is sorted by at first. */
	import type { Schema } from '../api/client.ts';
	import SmallLine from '../charts/SmallLine.svelte';
	import { percent } from '../format.ts';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import Badge from './Badge.svelte';
	import { at, perSecond, STATES } from './words.ts';

	let { routers }: { routers: readonly Schema['Router'][] } = $props();
	type Row = Schema['Router'];
	const RANK = { silent: 0, never: 1, reporting: 3 };
	const rank = (r: Row): number =>
		r.health.state === 'reporting' && r.health.faults.length > 0 ? 2 : RANK[r.health.state];
	const rows = $derived(
		routers.toSorted(
			(a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name, 'en', { numeric: true })
		)
	);
	const bare = (n: number | null): string => perSecond(n).replace(' a second', '');
	/** A router that never sent has no rate: nobody measured one. */
	const rate = (
		id: string,
		name: string,
		of: (h: Row['health']) => number,
		minor = false
	): Col<Row> => ({
		id,
		name,
		text: (r) => bare(r.health.state === 'never' ? null : of(r.health)),
		sort: (r) => (r.health.state === 'never' ? null : of(r.health)),
		right: true,
		minor
	});
	const cols: Col<Row>[] = [
		{
			id: 'name',
			name: 'Router',
			text: (r) => r.name,
			href: (r) => `/admin/routers/${r.id}`,
			sort: (r) => r.name
		},
		{ id: 'state', name: 'State', cell: state, sort: rank },
		{ id: 'site', name: 'Site', text: (r) => r.site.name, sort: (r) => r.site.name, minor: true },
		rate('now', 'Now', (h) => h.records_per_second),
		rate('average', 'Average', (h) => h.average, true),
		rate('low', 'Low', (h) => h.low, true),
		{ id: 'peak', name: 'Peak', cell: peak, sort: (r) => r.health.peak, right: true, minor: true },
		{
			id: 'lost',
			name: 'Lost',
			text: (r) => (r.health.state === 'reporting' ? percent(r.health.lost) : 'not known'),
			sort: (r) => (r.health.state === 'reporting' ? r.health.lost : null),
			right: true
		},
		{
			id: 'last',
			name: 'Last packet',
			text: (r) => at(r.health.last),
			sort: (r) => r.health.last,
			minor: true
		},
		{ id: 'trend', name: 'Past day', cell: trend, minor: true }
	];
</script>

{#snippet state(r: Row)}
	{const fault = $derived(r.health.faults[0])}
	<Badge
		tone={r.health.state === 'reporting' && fault ? 'attention' : STATES[r.health.state].tone}
		text={STATES[r.health.state].name}
	/>
	{#if fault}<small>{fault}</small>{/if}
{/snippet}
{#snippet peak(r: Row)}
	{bare(r.health.state === 'never' ? null : r.health.peak)}
	<small>{at(r.health.peak_at, '')}</small>
{/snippet}
{#snippet trend(r: Row)}<SmallLine values={r.health.trend} width={90} />{/snippet}

<DataTable
	caption="Routers, in records a second"
	{cols}
	{rows}
	key={(r) => String(r.id)}
	height={560}
	nothing="No router yet. Add one under Routers, or accept one that sends."
/>

<style>
	small {
		display: block;
		color: var(--ink-muted);
	}
</style>
