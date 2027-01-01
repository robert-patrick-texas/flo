<script lang="ts">
	/** The routers of a site, and whether each one reports. */
	import type { Schema } from '../api/client.ts';
	import Badge from '../admin/Badge.svelte';
	import { STATES } from '../admin/words.ts';
	import SmallLine from '../charts/SmallLine.svelte';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import { at } from '../time.ts';
	import { pageOf } from './open.ts';

	/** gateway: the sites whose firewalls this one lies behind, and the routers there that count what it sends. */
	let {
		rows,
		gateway
	}: {
		rows: readonly Schema['Router'][];
		gateway?: { name: string; counted_by: readonly Schema['Ref'][] } | undefined;
	} = $props();
	type Row = Schema['Router'];
	const cols: Col<Row>[] = [
		{
			id: 'name',
			name: 'Router',
			text: (r) => r.name,
			href: (r) => pageOf({ kind: 'router', id: String(r.id) }),
			sort: (r) => r.name
		},
		{ id: 'state', name: 'State', cell: state },
		{ id: 'last', name: 'Last packet', whole: true, text: (r) => at(r.health.last), minor: true },
		{ id: 'trend', name: 'Records, past day', cell: trend, minor: true }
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
{#snippet trend(r: Row)}<SmallLine values={r.health.trend} width={90} />{/snippet}

{#if gateway}<p>
		{#if gateway.counted_by.length > 0}
			What this site sends counts at {gateway.counted_by.map((r) => r.name).join(', ')}, as it
			arrives from the firewall of {gateway.name}.
		{:else}
			<span aria-hidden="true">▲</span> Nothing counts what this site sends: no router of {gateway.name}
			has an interface with the role firewall. An admin gives it one under Admin, Interfaces.
		{/if}
	</p>{/if}
<DataTable
	caption="Routers of this site"
	{cols}
	{rows}
	key={(r) => String(r.id)}
	height={300}
	nothing={gateway
		? 'It has no router of its own.'
		: 'No router of this site is in flo, so nobody measures what leaves it.'}
/>

<style>
	p {
		margin: 0 0 10px;
	}
	small {
		margin-left: 8px;
		color: var(--ink-secondary);
	}
</style>
