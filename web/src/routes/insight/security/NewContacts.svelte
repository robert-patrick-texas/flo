<script lang="ts">
	/** Networks that a host began a conversation with for the first time. */
	import type { Schema } from '#lib/api/client.ts';
	import type { Asked } from '#lib/ask/ask.ts';
	import EndCell from '#lib/explore/EndCell.svelte';
	import { count, words } from '#lib/format.ts';
	import type { PanelPin } from '#lib/frame/actions.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import { pageOf } from '#lib/entity/open.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import { when } from '#lib/time.ts';
	import { newNumbers } from './numbers.ts';
	import { KNOWN_HOSTS, newOf } from './security.ts';

	let { ask, pin }: { ask: Asked<Schema['NewContacts']>; pin: PanelPin } = $props();
	type Row = Schema['NewContact'];
	/** A host that is new itself has only new networks: they would hide the others. */
	let fresh = $state(false);
	const all = $derived(ask.data?.items ?? []);
	const ofNew = $derived(all.filter((r) => r.new_host).length);
	const part = $derived(fresh ? undefined : KNOWN_HOSTS);
	const rows = $derived(newOf(all, part));
	const KINDS: Record<string, string> = {
		provider: 'Provider',
		as: 'AS number',
		range: 'Known range',
		prefix: 'Network'
	};
	const cols: Col<Row>[] = [
		{ id: 'host', name: 'Host', cell: host, sort: (r) => r.host.name || r.host.address },
		{ id: 'net', name: 'New to it', cell: net, sort: (r) => r.network.name },
		{ id: 'far', name: 'Most with', cell: far, sort: (r) => r.far.address, minor: true },
		{
			id: 'app',
			name: 'Application',
			text: (r) => r.category.name,
			href: (r) => pageOf(r.category),
			sort: (r) => r.category.name,
			minor: true
		},
		{
			id: 'bytes',
			name: 'Sent',
			text: (r) => words(r.bytes, 'bytes'),
			sort: (r) => r.bytes,
			right: true
		},
		{
			id: 'first',
			name: 'First',
			text: (r) => when(Date.parse(r.first)),
			sort: (r) => r.first,
			right: true,
			minor: true
		}
	];
	const since = $derived.by(() => {
		if (!ask.data || ask.data.compared_from === ask.data.info.from)
			return 'There is nothing older to compare with';
		const from = Date.parse(ask.data.compared_from);
		const days = Math.round((Date.parse(ask.data.info.from) - from) / 86_400_000);
		return `Compared with everything since ${when(from)}${days > 1 ? `, ${days} days` : ''}`;
	});
</script>

{#snippet host(r: Row)}<EndCell end={r.host} />{#if r.new_host}<small>
			New host
		</small>{/if}{/snippet}
{#snippet far(r: Row)}<EndCell end={r.far} />{/snippet}
{#snippet net(r: Row)}{r.network.name}<small>
		{KINDS[r.network.kind] ?? ''}{r.network.detail ? `, ${r.network.detail}` : ''}
	</small>{/snippet}
{#snippet tools()}
	{#if ofNew > 0}<button class="quiet" aria-pressed={fresh} onclick={() => (fresh = !fresh)}>
			{fresh ? 'Leave new hosts out' : `Show ${count(ofNew)} of new hosts`}
		</button>{/if}
{/snippet}

<Panel
	title="New destinations"
	note={ask.data ? since : undefined}
	{ask}
	pin={{ ...pin, visual: part }}
	{tools}
	table={() => newNumbers(rows)}
	height={300}
	empty={(a) =>
		a.items.length === 0 &&
		a.info.coverage.status === 'complete' &&
		a.compared_from !== a.info.from}
>
	<DataTable
		caption="New destinations"
		{cols}
		{rows}
		key={(r) => `${r.host.address} ${r.network.kind} ${r.network.id}`}
		first={50}
		height={420}
		nothing={since.startsWith('There')
			? 'flo has no older flows to compare with. Choose a period that begins later.'
			: ask.data?.info.coverage.status === 'complete'
				? 'No host contacted a network for the first time.'
				: 'No new destination is known in the part of the period that has data.'}
	/>
</Panel>

<style>
	small {
		display: block;
		color: var(--ink-muted);
		font-size: 12px;
		line-height: 16px;
	}
	.quiet {
		white-space: nowrap;
	}
</style>
