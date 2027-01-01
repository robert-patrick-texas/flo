<script lang="ts">
	/** Host pairs: who the chosen hosts talked to, by the hour. The server sorts the list, and a click on a host chooses the two. */
	import { api, type Schema } from '#lib/api/client.ts';
	import ChartPanel from '#lib/explore/ChartPanel.svelte';
	import { explore } from '#lib/explore/choices.ts';
	import { distinct } from '#lib/explore/distinct.ts';
	import More from '#lib/explore/More.svelte';
	import { usePages } from '#lib/explore/pages.svelte.ts';
	import { count, plural } from '#lib/format.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import { when } from '#lib/time.ts';
	import OneWay from './OneWay.svelte';
	import { amount, keyOf, placeOf, sideOf, type Order } from './pairs.ts';

	type Pair = Schema['HostPair'];
	let order = $state('-bytes');
	const body = $derived.by((): Schema['HostPairsQuery'] => {
		const { selection, time } = focus.ask();
		return { ...(selection ? { selection } : {}), time, order: order as Order, limit: 100 };
	});
	const pages = usePages(
		'pairs',
		() => body,
		(cursor, signal) =>
			api.POST('/relations/pairs', { body: { ...body, ...(cursor ? { cursor } : {}) }, signal })
	);
	const first = $derived(pages.data?.pages[0]);
	const rows = $derived(distinct(pages.data?.pages.flatMap((p) => p.items) ?? [], keyOf));
	/** All that are chosen, as the server sorts by them. The graph opens some of them at most. */
	const chosen = $derived(focus.picked('host'));
	const both = $derived(focus.picked('far.host').length > 0);
	const side = (p: Pair) => sideOf(p, chosen);
	const at = (text: string): number => Date.parse(text);
	const cols: Col<Pair>[] = $derived([
		...(chosen.length > 1
			? [{ id: 'here', name: 'Host', text: (p: Pair) => side(p).here.name || side(p).here.id }]
			: []),
		{ id: 'other', name: 'Other host', cell: other },
		{ id: 'app', name: 'Application', text: (p) => p.application.name },
		{ id: 'sent', name: 'Sent', cell: sent, sort: (p) => side(p).sent, right: true },
		{
			id: 'received',
			name: 'Received',
			cell: received,
			sort: (p) => side(p).received,
			right: true
		},
		{ id: 'hours', name: 'Hours', text: (p) => count(p.hours), sort: (p) => p.hours, right: true },
		{ id: 'first', name: 'First', text: (p) => when(at(p.first)), sort: (p) => at(p.first) },
		{ id: 'last', name: 'Last', text: (p) => when(at(p.last)), sort: (p) => at(p.last) },
		{ id: 'began', name: 'Started by', text: (p) => side(p).began, minor: true }
	]);
</script>

{#snippet other(p: Pair)}
	{const h = $derived(side(p).other)}
	<span class="end">
		<button
			class="quiet"
			title={both ? undefined : 'Show what the two did'}
			onclick={() => focus.toggle('far.host', h.id, h.name)}
		>
			{h.name.split('.')[0] && h.name !== h.id ? h.name.split('.')[0] : h.id}
		</button>
		<small>{placeOf(h)}</small>
	</span>
{/snippet}
{#snippet bytes(n: number)}<span class={{ none: n === 0 }}>{amount(n)}</span>{/snippet}
{#snippet sent(p: Pair)}{@render bytes(side(p).sent)}{/snippet}
{#snippet received(p: Pair)}{@render bytes(side(p).received)}{/snippet}

<ChartPanel
	title="Host pairs"
	note={first && plural(first.total, 'row') + (order === '-bytes' ? ', the busiest first' : '')}
	height={420}
	ask={pages}
	info={first?.info}
	empty={() => rows.length === 0}
>
	{#snippet tools()}
		<a class="control" href={explore('/conversations')}>Open Conversations</a>
	{/snippet}
	<OneWay what="list" />
	<DataTable
		caption="The host pairs"
		{cols}
		{rows}
		key={keyOf}
		height={640}
		bind:order
		onorder={() => undefined}
	/>
	<More {pages} rows={rows.length} else="use flo pairs in a terminal" />
</ChartPanel>

<style>
	.end {
		display: grid;
		justify-items: start;
		min-width: 92px;
	}
	.quiet {
		min-height: max(24px, var(--touch));
		margin-left: -6px;
		white-space: normal;
		overflow-wrap: anywhere;
		text-align: left;
	}
	small {
		color: var(--ink-muted);
		font-size: 12px;
		line-height: 16px;
		overflow-wrap: anywhere;
	}
	.none {
		color: var(--ink-attention);
	}
	.control {
		height: max(28px, var(--touch));
		font-size: 13px;
		text-decoration: none;
	}
</style>
