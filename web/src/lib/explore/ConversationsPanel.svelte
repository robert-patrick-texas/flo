<script lang="ts">
	/** Conversations with both directions, and the routers that saw each one. */
	import { api, type Schema } from '../api/client.ts';
	import { chart } from '../ask/ask.ts';
	import { count, plural, words } from '../format.ts';
	import { focus } from '../state/focus.svelte.ts';
	import type { Term } from '../state/terms.ts';
	import type { Col } from '../table/DataTable.svelte';
	import { when } from '../time.ts';
	import Choice from './Choice.svelte';
	import EndCell from './EndCell.svelte';
	import PinButton from '../frame/PinButton.svelte';
	import ListPanel from './ListPanel.svelte';
	import { usePages } from './pages.svelte.ts';
	import { narrow } from './pick.ts';
	import { phone } from './screen.ts';
	import { appOf, lasted, STARTED } from './records.ts';
	import SeenBy from './SeenBy.svelte';

	type Talk = Schema['Conversation'];
	type Order = NonNullable<Schema['ConversationQuery']['order']>;
	interface Props {
		/** Rows of one page. */
		limit?: number;
		height?: number;
		note?: string | undefined;
		/** One more term, beside the selection of the page. It says which end is here. */
		also?: Term | undefined;
	}
	let {
		limit = 50,
		height = 640,
		note = 'Both directions of each, inside the period',
		also
	}: Props = $props();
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
			selection: [...(selection ?? []), ...(also ? [also] : [])],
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
	const amount = (v: number | null | undefined): string =>
		v == null ? 'not seen' : words(v, 'bytes');
	const wide: Col<Talk>[] = $derived([
		{ id: 'near', name: 'Here', cell: near },
		{ id: 'far', name: 'Other end', cell: far },
		{
			id: 'app',
			name: 'Application',
			text: appOf
		},
		{
			id: 'by',
			name: 'Started',
			text: (c) => STARTED[c.initiator],
			minor: true
		},
		{
			id: 'in',
			name: also ? '↑ To here' : '↑ In',
			text: (c) => amount(c.bytes_in),
			right: true
		},
		{
			id: 'out',
			name: also ? '↓ From here' : '↓ Out',
			text: (c) => amount(c.bytes_out),
			right: true
		},
		{
			id: 'long',
			name: 'Lasted',
			text: lasted,
			right: true,
			minor: true
		},
		{
			id: 'start',
			name: 'Began',
			text: (c) => when(Date.parse(c.start)),
			minor: true
		},
		{ id: 'seen', name: 'Seen by', cell: routers }
	]);
	/** A phone has room for both ends and the application below each other, and the two amounts. The window has the rest. */
	const narrowed: Col<Talk>[] = $derived([
		{ id: 'ends', name: 'Here, and the other end', cell: ends },
		...wide.filter((c) => ['in', 'out', 'seen'].includes(c.id))
	]);
	const cols = $derived(phone.current ? narrowed : wide);
	const keyOf = (c: Talk): string =>
		[c.near.address, c.near.port, c.far.address, c.far.port, c.protocol].join(' ');
	/** The routers that reported the missing direction of the rows of the first page. */
	const others = $derived(first?.add_router ?? []);
	/** Another router adds to the chosen ones. Where none is chosen, it shows only what it saw itself. */
	const chosen = $derived(focus.picked('router').length > 0);
</script>

{#snippet near(c: Talk)}<EndCell end={c.near} />{/snippet}
{#snippet far(c: Talk)}<EndCell end={c.far} />{/snippet}
{#snippet ends(c: Talk)}
	<EndCell end={c.near} /><EndCell end={c.far} /><small>{appOf(c)}</small>
{/snippet}
{#snippet routers(c: Talk)}
	<button class="quiet" onclick={() => (seen = c)}>
		{plural(new Set(c.seen_by.map((s) => s.router.id)).size, 'router')}
	</button>
{/snippet}

<ListPanel
	title="Conversations"
	{note}
	{height}
	pages={talks}
	file={{ conversations: body }}
	{cols}
	same={keyOf}
	stays={oneWay}
	nothing="No conversation shows one direction only."
>
	{#snippet tools()}
		<PinButton
			title="Conversations"
			source="listConversations"
			ask={() => ({ ...body })}
			info={first?.info}
		/>
		<Choice label="First" options={ORDERS} value={order} onchoose={(o) => (order = o)} />
	{/snippet}
	{#snippet above(page)}
		{#if page.one_way > 0 || oneWay}
			<div class="oneway">
				<p>
					{count(page.one_way)} show one direction only, as multicast always does.
					{others.length === 0
						? 'No router reported the other one of those listed first.'
						: `These routers reported the other one of some: ${others.map((r) => r.name).join(', ')}.`}
				</p>
				<button class="quiet" aria-pressed={oneWay} onclick={() => (oneWay = !oneWay)}>
					{oneWay ? 'Show all again' : 'Show only these'}
				</button>
				{#each chosen || body.view === 'counted' ? others : [] as r (r.id)}
					<button
						class="quiet"
						onclick={() => narrow([{ field: 'router', id: r.id, name: r.name }], true)}
					>
						{chosen ? 'Add' : 'Show what'}
						{r.name}{chosen ? '' : ' saw'}
					</button>
				{/each}
			</div>
		{/if}
	{/snippet}
</ListPanel>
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
	.quiet {
		white-space: nowrap;
	}
</style>
