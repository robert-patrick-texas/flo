<script lang="ts">
	/** Hosts that contact many others, and hosts that send unusually much. */
	import type { Schema } from '#lib/api/client.ts';
	import type { Asked } from '#lib/ask/ask.ts';
	import EndCell from '#lib/explore/EndCell.svelte';
	import { count, percent, words } from '#lib/format.ts';
	import type { PanelPin } from '#lib/frame/actions.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import { when } from '#lib/time.ts';
	import Scatter from './Scatter.svelte';
	import { fanNumbers, sentNumbers } from './numbers.ts';
	import { times, type Fan } from './security.ts';

	interface Props {
		hosts: Asked<Schema['FanOuts']>;
		bytes: Asked<Schema['FanOuts']>;
		/** What the two lists were asked. */
		body: Schema['Focus'];
	}
	let { hosts, bytes, body }: Props = $props();
	const known = (v: number | null, say: (v: number) => string): string =>
		v === null ? 'not known' : say(v);
	const name: Col<Fan> = {
		id: 'host',
		name: 'Host',
		cell: host,
		sort: (f) => f.host.name || f.host.address
	};
	const hour: Col<Fan> = {
		id: 'at',
		name: 'Hour',
		text: (f) => when(Date.parse(f.at)),
		sort: (f) => f.at,
		minor: true
	};
	const contacted: Col<Fan>[] = [
		name,
		{ id: 'hosts', name: 'Hosts', text: (f) => count(f.hosts), sort: (f) => f.hosts, right: true },
		{
			id: 'usual',
			name: 'Usual',
			text: (f) => known(f.usual, count),
			sort: (f) => f.usual,
			right: true
		},
		{
			id: 'ports',
			name: 'Ports',
			text: (f) => count(f.ports),
			sort: (f) => f.ports,
			right: true,
			minor: true
		},
		{
			id: 'answered',
			name: 'Answered',
			text: (f) => known(f.answered, percent),
			sort: (f) => f.answered,
			right: true
		},
		hour
	];
	const sent: Col<Fan>[] = [
		name,
		{
			id: 'bytes',
			name: 'Sent',
			text: (f) => words(f.bytes, 'bytes'),
			sort: (f) => f.bytes,
			right: true
		},
		{
			id: 'usual',
			name: 'Usual',
			text: (f) => known(f.usual_bytes, (v) => words(v, 'bytes')),
			sort: (f) => f.usual_bytes,
			right: true
		},
		{
			id: 'times',
			name: 'Against usual',
			text: (f) => times(f.bytes, f.usual_bytes),
			right: true,
			sort: (f) => (f.usual_bytes ? f.bytes / f.usual_bytes : null),
			minor: true
		},
		hour
	];
	const pin = $derived<PanelPin>({ source: 'listFanOut', ask: () => ({ ...body }) });
	const none = (a: Schema['FanOuts']): boolean => a.items.length === 0;
</script>

{#snippet host(f: Fan)}<EndCell end={f.host} />{/snippet}

<Panel
	title="Hosts that contact many others"
	note="Different hosts in the busiest hour"
	span={7}
	ask={hosts}
	{pin}
	height={380}
	empty={none}
	table={(a) => fanNumbers(a.items)}
>
	{#snippet children(a)}<Scatter rows={a.items} />{/snippet}
</Panel>
<Panel
	title="The busiest of them"
	note="A low share of answers is the sign of a scan"
	span={5}
	ask={hosts}
	{pin}
	height={380}
	empty={none}
	table={(a) => fanNumbers(a.items)}
>
	{#snippet children(a)}
		<DataTable
			caption="Hosts by contacts"
			cols={contacted.filter((c) => c !== hour && c.id !== 'ports')}
			rows={a.items}
			key={(f) => f.host.address}
			first={50}
			height={380}
			order="-hosts"
		/>
	{/snippet}
</Panel>
<Panel
	title="Hosts that send unusually much"
	note="Their most unusual hour, against the same hour of the 7 days before"
	span={12}
	ask={bytes}
	pin={{ ...pin, ask: () => ({ ...body, order: 'bytes' }) }}
	height={300}
	empty={none}
	table={(a) => sentNumbers(a.items)}
>
	{#snippet children(a)}
		<DataTable
			caption="Hosts by what they sent"
			cols={sent}
			rows={a.items}
			key={(f) => f.host.address}
			first={50}
			height={360}
		/>
	{/snippet}
</Panel>
