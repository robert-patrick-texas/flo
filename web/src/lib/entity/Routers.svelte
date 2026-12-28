<script lang="ts">
	/** The routers of a site, and whether each one reports. */
	import type { Schema } from '../api/client.ts';
	import Badge from '../admin/Badge.svelte';
	import { STATES } from '../admin/words.ts';
	import SmallLine from '../charts/SmallLine.svelte';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import { at } from '../time.ts';
	import { pageOf } from './open.ts';

	/** behind: the site whose firewall this one lies behind. */
	let { rows, behind }: { rows: readonly Schema['Router'][]; behind?: string | undefined } =
		$props();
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

<DataTable
	caption="Routers of this site"
	{cols}
	{rows}
	key={(r) => String(r.id)}
	height={300}
	nothing={behind
		? `It has no router of its own. The routers of ${behind} at the firewall count what it sends.`
		: 'No router of this site is in flo, so nobody measures what leaves it.'}
/>

<style>
	small {
		margin-left: 8px;
		color: var(--ink-secondary);
	}
</style>
