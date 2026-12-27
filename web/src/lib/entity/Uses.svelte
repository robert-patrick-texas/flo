<script lang="ts">
	/** The services on which a host answers, and how many hosts use each one. A click on a service narrows the page to it. */
	import type { Schema } from '../api/client.ts';
	import { narrow } from '../explore/pick.ts';
	import { count, percent, words } from '../format.ts';
	import { nameOf } from '../state/names.svelte.ts';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import { pageOf } from './open.ts';
	import { serviceOf } from './thing.ts';

	type Use = Schema['ServiceUse'];
	interface Props {
		rows: readonly Use[];
		more: boolean;
		unstarted: number | null;
		height?: number;
	}
	let { rows, more, unstarted, height = 320 }: Props = $props();
	const service = (r: Use): string => serviceOf(nameOf('protocol', String(r.protocol)), r.port);
	const cols: Col<Use>[] = [
		{ id: 'service', name: 'Service', cell: offered, sort: service },
		{
			id: 'app',
			name: 'Application',
			text: (r) => r.category.name,
			href: (r) => pageOf(r.category),
			sort: (r) => r.category.name
		},
		{
			id: 'clients',
			name: 'Clients',
			text: (r) => count(r.clients) + (r.outside > 0 ? `, ${count(r.outside)} outside` : ''),
			sort: (r) => r.clients,
			right: true
		},
		{
			id: 'bytes',
			name: 'Traffic',
			text: (r) => words(r.bytes, 'bytes'),
			sort: (r) => r.bytes,
			right: true
		}
	];
</script>

{#snippet offered(r: Use)}
	<button
		class="quiet"
		title="Show only {service(r)}"
		onclick={() => narrow([{ field: 'service', id: service(r) }])}
	>
		{service(r)}
	</button>
{/snippet}

<DataTable
	caption="Services"
	{cols}
	{rows}
	key={(r) => `${r.protocol} ${r.port} ${r.category.id}`}
	{height}
	nothing="Nobody was seen to start a conversation with it."
/>
{#if more}<p>These are the {rows.length} with the most traffic. There are more.</p>{/if}
{#if unstarted}<p>
		Nobody knows who started {percent(unstarted)} of its traffic. That is in no list of clients or servers.
	</p>{/if}

<style>
	.quiet {
		margin-left: -6px;
	}
	p {
		margin: 8px 0 0;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
</style>
