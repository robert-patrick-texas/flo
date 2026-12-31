<script lang="ts">
	/** The names that people give to addresses and ports inside, and which of them the Internet reaches. */
	import { useQueryClient } from '@tanstack/svelte-query';
	import { api } from '#lib/api/client.ts';
	import Acts from '#lib/admin/Acts.svelte';
	import Filter from '#lib/admin/Filter.svelte';
	import Find from '#lib/admin/Find.svelte';
	import Listing from '#lib/admin/Listing.svelte';
	import { usePages } from '#lib/admin/lists.ts';
	import Remove from '#lib/admin/Remove.svelte';
	import {
		dayOf,
		insideOf,
		missing,
		outsideOf,
		serviceOf,
		tagsIn,
		type Server
	} from '#lib/admin/enterprise.ts';
	import ServerForm from '#lib/admin/ServerForm.svelte';
	import { systemName } from '#lib/admin/sources.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import Chips from '#lib/define/Chips.svelte';
	import Head from '#lib/define/Head.svelte';
	import Show from '#lib/define/Show.svelte';
	import { pageOf } from '#lib/entity/open.ts';
	import { phone } from '#lib/explore/screen.ts';
	import { plural } from '#lib/format.ts';
	import { rooted } from '#lib/root.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import type { Col } from '#lib/table/DataTable.svelte';
	import { at, day } from '#lib/time.ts';
	import Grouped from './Grouped.svelte';
	import {
		alsoAt,
		entriesOf,
		filterOf,
		GROUPS,
		nothing,
		SHOW,
		type By,
		type Row
	} from './groups.ts';

	let find = $state('');
	let editing = $state.raw<Server | 'new' | null>(null);
	let removing = $state.raw<Server | null>(null);
	const show = $derived(SHOW.find((s) => s.value === focus.option('show'))?.value ?? 'all');
	const by = $derived(GROUPS.find((g) => g.value === focus.option('group'))?.value ?? 'site');
	const filter = $derived(filterOf(find, show));
	const none = $derived(nothing(find, show, session.me?.role));
	const client = useQueryClient();
	/** What one of them says of it holds for all. */
	const one = useGet(
		() => ['enterprise-servers', 'counting'],
		(signal) => api.GET('/enterprise-servers', { params: { query: { limit: 1 } }, signal })
	);
	const some = $derived(one.data?.items[0]);
	const counting = $derived(some?.counting ?? false);
	/** No event says that the count is done. So this small question asks again until it is, and then the lists do, once. */
	const AGAIN = 15_000;
	let waited = false;
	$effect(() => {
		if (counting) {
			waited = true;
			const timer = setInterval(() => void one.refetch(), AGAIN);
			return () => clearInterval(timer);
		}
		if (waited) void client.invalidateQueries({ queryKey: ['enterprise-servers'] });
		waited = false;
	});
	const cols: Col<Row, By>[] = [
		{ id: 'name', name: 'Name', cell: named, sort: (r) => r.name },
		{ id: 'inside', name: 'Inside', cell: inside },
		{ id: 'public', name: 'Public', cell: outside, minor: true },
		{
			id: 'organization',
			name: 'Organization',
			cell: owner,
			sort: (r) => r.entries[0]?.organization?.name,
			minor: true
		},
		{
			id: 'bytes_day',
			name: 'Past day',
			cell: traffic,
			sort: (r) => r.bytes_day,
			minor: true,
			right: true
		},
		{ id: 'source', name: 'Source', cell: source, sort: (r) => r.source, minor: true },
		{ id: 'do', name: session.may('operator') ? 'Do' : '', cell: act }
	];
</script>

{#snippet named(r: Row)}<a class="name" href={pageOf({ kind: 'server', id: String(r.id) })}>
		{r.name}
	</a>
	{#if r.to}<small class="second">Until {at(r.to)}</small>{/if}
	{#if tagsIn(entriesOf(r)).length > 0}<div class="tags">
			<Chips items={tagsIn(entriesOf(r))} what="tags" />
		</div>{/if}{/snippet}
{#snippet inside(r: Row)}
	{const here = $derived(entriesOf(r))}
	{const one = $derived(here[0])}
	<div class="address">
		{#if one}{insideOf(one)}
			<small class="second">
				{[
					`${one.ports?.length ? serviceOf(one).split(' ')[0] : serviceOf(one)}${here.length > 1 ? `, and ${here.length - 1} more` : ''}`,
					alsoAt(r)
				]
					.filter(Boolean)
					.join('. ')}
			</small>
		{:else}No address{/if}
		<!-- A phone has no room for the column. -->
		{#if phone.current && (r.reached || here.some((e) => e.public !== 'no'))}<div class="below">
				{@render outside(r)}
			</div>{/if}
	</div>
{/snippet}
{#snippet outside(r: Row)}
	{const here = $derived(entriesOf(r))}
	{const nat = $derived(here.filter((e) => e.public === 'other'))}
	{const same = $derived(here.filter((e) => e.public === 'same'))}
	<!-- The number is that of the whole server, and only its addresses that are not public count. -->
	{const reached = $derived(here.some((e) => e.public === 'no') ? r.reached : 0)}
	<div class="address">
		{#if reached}<span class="finding">
				<span aria-hidden="true">▲</span> Reached, not marked
			</span>
			<small class="second">{plural(reached, 'Internet client')} in the past day</small>
		{/if}
		{#if nat[0]}{outsideOf(nat[0])}
			<small class="second">
				NAT{nat.length > 1 ? `, and ${nat.length - 1} more` : ''}{same.length > 0
					? '. Another one at its own address'
					: ''}
			</small>
		{:else if same[0]}At its own address
			<small class="second">
				{same[0].range}{same.length > 1 ? `, and ${same.length - 1} more` : ''}
			</small>
		{:else if !reached}No{/if}
	</div>
{/snippet}
{#snippet owner(r: Row)}{entriesOf(r)[0]?.organization?.name ?? 'None'}{/snippet}
{#snippet traffic(r: Row)}{dayOf(r)}{#if alsoAt(r) && r.bytes_day}<small class="second">
			at all its sites
		</small>{/if}{/snippet}
{#snippet source(r: Row)}{systemName(r.source)}{#if r.source === 'flo' && r.updated_by}<small
			class="second"
		>
			{r.updated_by}, {day(Date.parse(r.changed_at))}
		</small>{/if}{/snippet}
{#snippet act(r: Row)}<Acts
		name={r.name}
		{...session.may('operator') ? { onchange: () => (editing = r) } : {}}
		{...session.may('admin') ? { ondelete: () => (removing = r) } : {}}
	>
		<Show
			field="server"
			id={String(r.id)}
			name={r.name}
			text={phone.current ? 'Traffic' : 'Show traffic'}
		/>
	</Acts>{/snippet}

<svelte:head><title>Servers · flo</title></svelte:head>
<main>
	<Head
		title="Servers"
		lead="Name your servers once, by address and port. flo then shows their traffic by that name, on every page."
	>
		{#if session.may('operator')}<button class="control" onclick={() => (editing = 'new')}>
				Add a server
			</button>{/if}
	</Head>
	{#if counting}<p class="banner" role="status">
			flo is counting the stored days by server. Until that is done, an amount can be missing, or be
			that of before a change.
		</p>{/if}
	<div class="filters">
		<Find label="Find a name, an address, a tag" bind:value={find} />
		<Filter label="Show" name="show" options={SHOW} />
		<Filter label="Group by" name="group" options={GROUPS} />
		{#if session.may('admin')}<a class="quiet" href={rooted('/admin/imports?kind=servers')}>
				Import a file
			</a>{/if}
	</div>
	{#key by}
		{#if by === 'none'}
			{const list = usePages<Row, By>(
				() => ['enterprise-servers', filter],
				(page, signal) =>
					api.GET('/enterprise-servers', { params: { query: { ...page, ...filter } }, signal }),
				'name'
			)}
			<Listing title="Servers" ask={list} {cols} key={(r) => String(r.id)} nothing={none} />
		{:else}
			<Grouped {by} {filter} {cols} nothing={none} why={some ? missing(some) : 'Not known'} />
		{/if}
	{/key}
</main>
{#if editing}<ServerForm
		server={editing === 'new' ? undefined : editing}
		onclose={() => (editing = null)}
	/>{/if}
{#if removing}
	{const r = $derived(removing)}
	<Remove
		name={r.name}
		onclose={() => (removing = null)}
		send={() =>
			api.DELETE('/enterprise-servers/{id}', {
				params: { path: { id: r.id }, query: { revision: r.revision } }
			})}
	>
		<p>
			This cannot be undone, and its name goes from the traffic of the past too. To keep that,
			change it and give it an end instead.
		</p>
	</Remove>
{/if}

<style>
	p {
		margin: 0;
	}
	.banner {
		margin-bottom: 16px;
	}
	.filters {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px 16px;
		margin-bottom: 12px;
	}
	.name {
		display: block;
		min-width: 84px;
	}
	.tags {
		margin-top: 2px;
		font-size: 11.5px;
	}
	/* A long IPv6 address breaks anywhere. The least width keeps each IPv4 address in one piece. */
	.address {
		min-width: 106px;
		overflow-wrap: anywhere;
	}
	.below {
		margin-top: 4px;
	}
	.finding {
		color: var(--ink-warning);
	}
</style>
