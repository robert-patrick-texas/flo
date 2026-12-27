<script lang="ts">
	/** Conversations with both directions, and the routers that saw each one. */
	import { api, type Schema } from '../api/client.ts';
	import { exportAll } from '../ask/exports.ts';
	import { chart } from '../ask/ask.ts';
	import { count, plural, words } from '../format.ts';
	import Panel from '../frame/Panel.svelte';
	import { focus } from '../state/focus.svelte.ts';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import { length, when } from '../time.ts';
	import Choice from './Choice.svelte';
	import EndCell from './EndCell.svelte';
	import { MOST_PAGES, usePages } from './pages.svelte.ts';
	import { narrow } from './pick.ts';
	import { phone } from './screen.ts';
	import SeenBy from './SeenBy.svelte';

	type Talk = Schema['Conversation'];
	type Order = NonNullable<Schema['ConversationQuery']['order']>;
	interface Props {
		span?: number;
		/** Rows of one page. */
		limit?: number;
		height?: number;
		full?: string;
	}
	let { span = 12, limit = 50, height = 640, full }: Props = $props();
	const ORDERS: readonly { id: Order; name: string }[] = [
		{ id: 'largest', name: 'Largest' },
		{ id: 'longest', name: 'Longest' },
		{ id: 'newest', name: 'Newest' }
	];
	let order = $state<Order>('largest');
	let oneWay = $state(false);
	let seen = $state<Talk | null>(null);
	const body = $derived.by((): Schema['ConversationQuery'] => {
		const { selection, direction, time, view } = chart({ kind: 'total' });
		return {
			...(selection ? { selection } : {}),
			...(direction ? { direction } : {}),
			time,
			view,
			order,
			limit,
			...(oneWay ? { one_way: true } : {})
		};
	});
	const talks = usePages(
		'conversations',
		() => body,
		(cursor, signal) =>
			api.POST('/conversations', { body: { ...body, ...(cursor ? { cursor } : {}) }, signal })
	);
	const first = $derived(talks.data?.pages[0]);
	const rows = $derived(talks.data?.pages.flatMap((p) => p.items) ?? []);
	const amount = (v: number | null | undefined): string =>
		v == null ? 'not seen' : words(v, 'bytes');
	const seconds = (c: Talk): number => (Date.parse(c.end) - Date.parse(c.start)) / 1000;
	const STARTED = { near: 'here', far: 'other end', unknown: 'not known' };
	const wide: Col<Talk>[] = [
		{ id: 'near', name: 'Here', cell: near, sort: (c) => c.near.name || c.near.address },
		{ id: 'far', name: 'Other end', cell: far, sort: (c) => c.far.name || c.far.address },
		{
			id: 'app',
			name: 'Application',
			text: (c) => `${c.category.name}, ${c.protocol_name}`,
			sort: (c) => c.category.name
		},
		{
			id: 'by',
			name: 'Started',
			text: (c) => STARTED[c.initiator],
			sort: (c) => c.initiator,
			minor: true
		},
		{
			id: 'in',
			name: '↑ In',
			text: (c) => amount(c.bytes_in),
			sort: (c) => c.bytes_in,
			right: true
		},
		{
			id: 'out',
			name: '↓ Out',
			text: (c) => amount(c.bytes_out),
			sort: (c) => c.bytes_out,
			right: true
		},
		{
			id: 'long',
			name: 'Lasted',
			text: (c) => length(seconds(c)),
			sort: seconds,
			right: true,
			minor: true
		},
		{
			id: 'start',
			name: 'Began',
			text: (c) => when(Date.parse(c.start)),
			sort: (c) => Date.parse(c.start),
			minor: true
		},
		{ id: 'seen', name: 'Seen by', cell: routers }
	];
	/** A phone has room for both ends below each other, and the two amounts. */
	const narrowed: Col<Talk>[] = [
		{ id: 'ends', name: 'Here, and the other end', cell: ends },
		...wide.filter((c) => ['in', 'out', 'seen'].includes(c.id))
	];
	const cols = $derived(phone.current ? narrowed : wide);
	const keyOf = (c: Talk): string =>
		[c.near.address, c.near.port, c.far.address, c.far.port, c.protocol].join(' ');
	/** Another router adds to the chosen ones. Where none is chosen, one would take traffic away. */
	const others = $derived(focus.picked('router').length > 0 ? (first?.add_router ?? []) : []);
</script>

{#snippet near(c: Talk)}<EndCell end={c.near} />{/snippet}
{#snippet far(c: Talk)}<EndCell end={c.far} />{/snippet}
{#snippet ends(c: Talk)}<EndCell end={c.near} /><EndCell end={c.far} />{/snippet}
{#snippet routers(c: Talk)}
	<button class="quiet" onclick={() => (seen = c)}>
		{plural(new Set(c.seen_by.map((s) => s.router.id)).size, 'router')}
	</button>
{/snippet}

<Panel
	title="Conversations"
	note="Both directions of each, inside the period"
	{span}
	height={Math.min(height, 420)}
	ask={talks}
	empty={() => rows.length === 0 && !oneWay}
	{...full ? { full } : {}}
>
	{#snippet tools()}
		<Choice label="First" options={ORDERS} value={order} onchoose={(o) => (order = o)} />
		<button class="control small" onclick={() => void exportAll({ conversations: body })}>
			Save all as CSV
		</button>
	{/snippet}
	{#if first && (first.one_way > 0 || oneWay)}
		<div class="oneway">
			<p>
				{count(first.one_way)} show one direction only{others.length > 0
					? ': no chosen router carried the other one'
					: ': no router reported the other one'}.
			</p>
			<button class="quiet" aria-pressed={oneWay} onclick={() => (oneWay = !oneWay)}>
				{oneWay ? 'Show all again' : 'Show only these'}
			</button>
			{#each others as r (r.id)}
				<button
					class="quiet"
					onclick={() => narrow([{ field: 'router', id: r.id, name: r.name }], true)}
				>
					Add {r.name}
				</button>
			{/each}
		</div>
	{/if}
	<DataTable
		caption="List of conversations"
		{cols}
		{rows}
		key={keyOf}
		{height}
		nothing="No conversation shows one direction only."
	/>
	<p class="foot">
		{count(rows.length)} shown.
		{#if talks.hasNextPage}
			<button
				class="quiet"
				aria-disabled={talks.isFetchingNextPage}
				onclick={() => talks.isFetchingNextPage || void talks.fetchNextPage()}
			>
				{talks.isFetchingNextPage ? 'Loading more' : 'Show more'}
			</button>
		{:else if (talks.data?.pages.length ?? 0) >= MOST_PAGES}
			The list ends here. Select less, or save all of them.
		{/if}
	</p>
</Panel>
{#if seen}<SeenBy talk={seen} onclose={() => (seen = null)} />{/if}

<style>
	.oneway {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 2px 10px;
		margin-bottom: 6px;
		padding: 5px 10px;
		border-radius: 6px;
		background: var(--tint);
		font-size: 13px;
	}
	p {
		margin: 0;
	}
	.foot {
		padding-top: 8px;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
	.small {
		height: max(28px, var(--touch));
		font-size: 13px;
	}
	.quiet {
		white-space: nowrap;
	}
	@media (max-width: 760px) {
		.small {
			display: none;
		}
	}
</style>
