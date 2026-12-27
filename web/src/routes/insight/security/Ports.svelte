<script lang="ts">
	/** Ports that somebody answers on, and that few hosts use. */
	import type { Schema } from '#lib/api/client.ts';
	import type { Asked } from '#lib/ask/ask.ts';
	import EndCell from '#lib/explore/EndCell.svelte';
	import { count, words } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';

	let { ask }: { ask: Asked<Schema['RarePorts']> } = $props();
	type Row = Schema['RarePort'];
	const service = (r: Row): string => `${r.protocol_name.toLowerCase()}/${r.port}`;
	/** The conversations of one port, with the selection of now. */
	const talks = (r: Row): string => {
		const now = focus.ask('service');
		return focus.hrefOf('/explore/conversations', {
			...now,
			selection: [...(now.selection ?? []), { field: 'service', values: [service(r)] }]
		});
	};
	const cols: Col<Row>[] = [
		{ id: 'port', name: 'Port', text: service, href: talks, sort: (r) => r.port },
		{ id: 'hosts', name: 'Hosts', text: (r) => count(r.hosts), sort: (r) => r.hosts, right: true },
		{
			id: 'client',
			name: 'Most from',
			cell: client,
			sort: (r) => r.client.name || r.client.address
		},
		{ id: 'server', name: 'To', cell: server, sort: (r) => r.server.name || r.server.address },
		{
			id: 'bytes',
			name: 'Amount',
			text: (r) => words(r.bytes, 'bytes'),
			sort: (r) => r.bytes,
			right: true
		}
	];
</script>

{#snippet client(r: Row)}<EndCell end={r.client} />{/snippet}
{#snippet server(r: Row)}<EndCell end={{ ...r.server, port: 0 }} />{/snippet}

<Panel
	title="Rare ports"
	note="In use by 5 hosts or fewer"
	span={7}
	{ask}
	height={320}
	empty={(a) => a.items.length === 0 && a.info.coverage.status === 'complete'}
>
	{#snippet children(a)}
		<DataTable
			caption="Rare ports"
			{cols}
			rows={a.items}
			key={(r) => service(r)}
			height={380}
			nothing="No rare port is known in the part of the period that has data."
		/>
	{/snippet}
</Panel>
