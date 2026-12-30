<script lang="ts">
	/** The list of watched and threat ranges, to add, change and disable. Only an admin deletes. Each look at it is in the audit, and an open page is one look. */
	import Acts from '#lib/admin/Acts.svelte';
	import Badge from '#lib/admin/Badge.svelte';
	import Editor from '#lib/admin/Editor.svelte';
	import Filter from '#lib/admin/Filter.svelte';
	import Find from '#lib/admin/Find.svelte';
	import Listing from '#lib/admin/Listing.svelte';
	import { addressOrder, type OrderOf, shownState, usePages } from '#lib/admin/lists.ts';
	import Remove from '#lib/admin/Remove.svelte';
	import { KEEPERS } from '#lib/admin/words.ts';
	import { api, type Schema } from '#lib/api/client.ts';
	import { count } from '#lib/format.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import type { Col } from '#lib/table/DataTable.svelte';
	import { at } from '#lib/time.ts';
	import RangeForm from './RangeForm.svelte';
	import { ending, searched } from './security.ts';

	type Row = Schema['WatchRange'];
	type Order = OrderOf<'/watch-ranges'>;
	const SOON = 5000;
	let find = $state('');
	let adding = $state(false);
	let editing = $state.raw<Row | null>(null);
	let turning = $state.raw<Row | null>(null);
	let removing = $state.raw<Row | null>(null);
	const kept = $derived(shownState());
	const list = usePages<Row, Order>(
		() => ['watch-ranges', find, kept],
		(page, signal) =>
			api.GET('/watch-ranges', { params: { query: { ...page, find, state: kept } }, signal }),
		''
	);
	/** A search goes on in the background, and the list says how far it is. */
	const busy = $derived(
		list.data?.items.some((r) => r.search?.state === 'waiting' || r.search?.state === 'running')
	);
	$effect(() => {
		if (!busy) return;
		const timer = setInterval(() => {
			if (!document.hidden) void list.refetch();
		}, SOON);
		return () => clearInterval(timer);
	});
	const cols: Col<Row, Order>[] = [
		{ id: 'prefix', name: 'Range', cell: range, sort: (r) => addressOrder(r.prefix) },
		{ id: 'reason', name: 'Reason and owner', cell: why, sort: (r) => r.reason },
		{ id: 'expires', name: 'Watched until', cell: until, sort: (r) => r.expires, minor: true },
		{
			id: 'contacts_week',
			name: 'Records, 7 days',
			cell: week,
			sort: (r) => r.contacts_week,
			right: true
		},
		{ id: 'search', name: 'Earlier contact', text: (r) => searched(r.search), minor: true },
		{ id: 'do', name: 'Do', cell: act }
	];
</script>

{#snippet range(r: Row)}
	{r.prefix}
	<small>
		<b class={r.class}>{r.class === 'threat' ? 'Threat' : 'Watched'}</b>{r.enabled
			? ''
			: ', disabled'}
	</small>
{/snippet}
{#snippet why(r: Row)}{r.reason}<small>
		{r.source === 'csv' ? `From the file ${r.owner}` : r.owner}
	</small>{/snippet}
{#snippet until(r: Row)}
	{const e = $derived(ending(r.expires, Date.now()))}
	{#if e.tone}<Badge tone={e.tone} text={e.text} />{:else}{e.text}{/if}
{/snippet}
{#snippet week(r: Row)}
	{r.contacts_week === null ? 'not known' : count(r.contacts_week)}
	{#if r.last_contact}<small>last {at(r.last_contact)}</small>{/if}
{/snippet}
{#snippet act(r: Row)}
	<Acts
		name={r.prefix}
		onchange={() => (editing = r)}
		{...session.may('admin') ? { ondelete: () => (removing = r) } : {}}
	>
		<button class="quiet" onclick={() => (turning = r)}>
			{r.enabled ? 'Disable' : 'Enable'}<span class="sr-only"> {r.prefix}</span>
		</button>
	</Acts>
{/snippet}

<div class="grid one">
	<div class="whole">
		<Listing
			title="Watched and threat ranges"
			ask={list}
			{cols}
			key={(r) => String(r.id)}
			nothing={find
				? `No range has "${find}" in it.`
				: kept === 'disabled'
					? 'No range is disabled.'
					: 'No range is watched yet. Add the first one: flo then looks for earlier contact too.'}
		>
			{#snippet filters()}
				<button class="control" onclick={() => (adding = true)}>Watch a range</button>
				<Find label="Find a range, an owner or a reason" bind:value={find} />
				<Filter label="Show" name="state" options={KEEPERS} />
			{/snippet}
		</Listing>
	</div>
</div>
{#if adding}<RangeForm onclose={() => (adding = false)} />{/if}
{#if editing}<RangeForm range={editing} onclose={() => (editing = null)} />{/if}
{#if turning}
	{const r = $derived(turning)}
	<Editor
		title="{r.enabled ? 'Disable' : 'Enable'} {r.prefix}?"
		main={r.enabled ? 'Disable' : 'Enable'}
		plain
		said="{r.prefix} is {r.enabled ? 'disabled' : 'watched again'}."
		onclose={() => (turning = null)}
		send={() =>
			api.PUT('/watch-ranges/{id}', {
				params: { path: { id: r.id }, query: { revision: r.revision } },
				body: {
					prefix: r.prefix,
					class: r.class,
					owner: r.owner,
					reason: r.reason,
					expires: r.expires,
					enabled: !r.enabled
				}
			})}
	>
		<p>
			{r.enabled
				? 'flo then no longer looks at contact with it, and no alert opens for it. The entry stays here, and you can enable it again.'
				: 'flo looks at contact with it from now on, and searches the stored flows for earlier contact.'}
		</p>
	</Editor>
{/if}
{#if removing}
	{const r = $derived(removing)}
	<Remove
		name={r.prefix}
		onclose={() => (removing = null)}
		send={() =>
			api.DELETE('/watch-ranges/{id}', {
				params: { path: { id: r.id }, query: { revision: r.revision } }
			})}
	/>
{/if}

<style>
	.whole {
		grid-column: span 12;
		min-width: 0;
	}
	small {
		display: block;
		color: var(--ink-muted);
		font-size: 12px;
		line-height: 17px;
	}
	.threat {
		color: var(--ink-error);
	}
	p {
		margin: 0;
	}
</style>
