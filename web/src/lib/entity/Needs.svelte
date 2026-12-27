<script lang="ts">
	/** The servers that something uses: a server to work, or a site. Each one stands here once for each of its services. */
	import type { Schema } from '../api/client.ts';
	import { count, words } from '../format.ts';
	import { nameOf } from '../state/names.svelte.ts';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import { at } from '../time.ts';
	import EndCell from '../explore/EndCell.svelte';
	import { pageOf } from './open.ts';
	import { serviceOf } from './thing.ts';

	type Need = Schema['ServiceNeed'];
	interface Props {
		caption: string;
		rows: readonly Need[];
		nothing: string;
		/** How many hosts use it. Of one server it is always one. */
		clients?: boolean;
		height?: number;
	}
	let { caption, rows, nothing, clients = false, height = 360 }: Props = $props();
	const cols: Col<Need>[] = $derived([
		{
			id: 'server',
			name: 'Server',
			cell: server,
			sort: (r: Need) => r.server.name || r.server.address
		},
		{
			id: 'service',
			name: 'Service',
			text: (r: Need) => serviceOf(nameOf('protocol', String(r.protocol)), r.server.port)
		},
		{
			id: 'app',
			name: 'Application',
			text: (r: Need) => r.category.name,
			href: (r: Need) => pageOf(r.category),
			sort: (r: Need) => r.category.name
		},
		...(clients
			? [
					{
						id: 'clients',
						name: 'Hosts',
						text: (r: Need) => count(r.clients),
						sort: (r: Need) => r.clients,
						right: true,
						minor: true
					}
				]
			: []),
		{
			id: 'bytes',
			name: 'Traffic',
			text: (r: Need) => words(r.bytes, 'bytes'),
			sort: (r: Need) => r.bytes,
			right: true
		},
		{
			id: 'last',
			name: 'Last used',
			whole: true,
			text: (r: Need) => at(r.last),
			sort: (r: Need) => r.last,
			minor: true
		}
	]);
</script>

{#snippet server(r: Need)}<EndCell end={r.server} page="/servers" />{/snippet}

<DataTable
	{caption}
	{cols}
	{rows}
	key={(r) => `${r.server.address} ${r.protocol} ${r.server.port} ${r.category.id}`}
	{height}
	{nothing}
/>
