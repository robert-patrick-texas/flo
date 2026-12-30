<script lang="ts">
	/** The name of each host: the one that somebody gave, else the one from a name server. */
	import { api, type Schema } from '#lib/api/client.ts';
	import Acts from '#lib/admin/Acts.svelte';
	import Filter from '#lib/admin/Filter.svelte';
	import Find from '#lib/admin/Find.svelte';
	import Listing from '#lib/admin/Listing.svelte';
	import { addressOrder, usePages, type OrderOf } from '#lib/admin/lists.ts';
	import Remove from '#lib/admin/Remove.svelte';
	import { useGet } from '#lib/ask/ask.ts';
	import Head from '#lib/define/Head.svelte';
	import { toHost } from '#lib/entity/open.ts';
	import { phone } from '#lib/explore/screen.ts';
	import { rooted } from '#lib/root.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import type { Col } from '#lib/table/DataTable.svelte';
	import { at } from '#lib/time.ts';
	import ClearNames from './ClearNames.svelte';
	import NameForm from './NameForm.svelte';
	import { from, LOOKUPS, nothing, SHOW } from './words.ts';

	type Row = Schema['HostName'];
	type By = OrderOf<'/host-names'>;
	let find = $state('');
	let editing = $state.raw<Row | 'new' | null>(null);
	let removing = $state.raw<Row | null>(null);
	let clearing = $state(false);
	const show = $derived(SHOW.find((s) => s.value === focus.option('show'))?.value ?? 'all');
	const names = usePages<Row, By>(
		() => ['host-names', find, show],
		(page, signal) => {
			const given = show === 'all' ? {} : { given: show === 'given' };
			return api.GET('/host-names', { params: { query: { ...page, find, ...given } }, signal });
		},
		'address'
	);
	const options = useGet(
		() => ['options', LOOKUPS],
		(signal) => api.GET('/options', { signal }),
		() => session.may('admin') && !find && show !== 'given' && names.data?.total === 0
	);
	const lookups = $derived(options.data?.items.find((o) => o.key === LOOKUPS)?.value);
	const cols: Col<Row, By>[] = [
		{ id: 'address', name: 'Address', cell: address, sort: (r) => addressOrder(r.address) },
		{ id: 'name', name: 'Name', cell: named, sort: (r) => r.name, minor: true },
		{ id: 'given', name: 'From', text: from, sort: (r) => Number(r.given), minor: true },
		{
			id: 'changed_at',
			name: 'Changed',
			whole: true,
			text: (r) => at(r.changed_at),
			sort: (r) => r.changed_at,
			minor: true
		},
		...(session.may('operator') ? [{ id: 'do', name: 'Do', cell: act }] : [])
	];
</script>

<!-- A phone has room for one column beside the buttons: there the name stands below its address. -->
{#snippet address(r: Row)}<button
		class="quiet address"
		title="Open the page of this host"
		onclick={() => toHost(r.address)}
	>
		{r.address}
	</button>
	{#if phone.current}{@render named(r)}<small>{from(r)}</small>{/if}{/snippet}
{#snippet named(r: Row)}<div class="name">{r.name}</div>{/snippet}
{#snippet act(r: Row)}{#if r.given}<Acts
			name={r.address}
			onchange={() => (editing = r)}
			{...session.may('admin') ? { ondelete: () => (removing = r) } : {}}
		/>{:else}<button class="quiet" onclick={() => (editing = r)}>
			Give a name<span class="sr-only"> to {r.address}</span>
		</button>{/if}{/snippet}

<svelte:head><title>Host names · flo</title></svelte:head>
<main>
	<Head
		title="Host names"
		lead="flo shows these names beside addresses. A given name wins over the one from a name server."
	>
		{#if session.may('operator')}<button class="control" onclick={() => (editing = 'new')}>
				Add a name
			</button>{/if}
	</Head>
	<Listing
		title="Host names"
		ask={names}
		{cols}
		key={(r) => String(r.id)}
		nothing={nothing({
			find,
			show,
			role: session.me?.role ?? 'read-only',
			lookups: lookups === undefined ? undefined : lookups === 'true'
		})}
	>
		{#snippet filters()}
			<Find label="Find a name, an address or a range" bind:value={find} />
			<Filter label="Show" name="show" options={SHOW} />
			{#if session.may('admin')}
				<a class="quiet" href={rooted('/admin/imports?kind=hosts')}>Import a file</a>
				<button class="quiet" onclick={() => (clearing = true)}>Clear looked-up names</button>
			{/if}
		{/snippet}
	</Listing>
</main>
{#if editing}<NameForm
		of={editing === 'new' ? undefined : editing}
		onclose={() => (editing = null)}
	/>{/if}
{#if clearing}<ClearNames onclose={() => (clearing = false)} />{/if}
{#if removing}
	{const r = $derived(removing)}
	<Remove
		name={r.name}
		onclose={() => (removing = null)}
		send={() =>
			api.DELETE('/host-names/{id}', {
				params: { path: { id: r.id }, query: { revision: r.revision ?? 0 } }
			})}
	>
		<p>If a name server said a name for {r.address}, that one shows again.</p>
	</Remove>
{/if}

<style>
	p {
		margin: 0;
	}
	/* A long IPv6 address or name breaks anywhere. The least width keeps each IPv4 address in one piece. */
	.address {
		min-width: 118px;
		min-height: max(20px, var(--touch));
		margin-left: -6px;
		overflow-wrap: anywhere;
		white-space: normal;
		text-align: left;
	}
	.name {
		overflow-wrap: anywhere;
	}
	small {
		color: var(--ink-muted);
	}
</style>
