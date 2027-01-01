<script lang="ts">
	/** The sites of flo. */
	import { api, type Schema } from '../api/client.ts';
	import { count } from '../format.ts';
	import { linkTo } from '../links.ts';
	import { rooted } from '../root.ts';
	import type { Col } from '../table/DataTable.svelte';
	import Acts from './Acts.svelte';
	import Badge from './Badge.svelte';
	import Filter from './Filter.svelte';
	import Find from './Find.svelte';
	import Listing from './Listing.svelte';
	import { type OrderOf, shownState, usePages } from './lists.ts';
	import Remove from './Remove.svelte';
	import SiteForm from './SiteForm.svelte';
	import { KEEPERS, SITE_KINDS } from './words.ts';

	let { adding = $bindable(false) }: { adding?: boolean } = $props();
	type Row = Schema['Site'];
	type Order = OrderOf<'/sites'>;
	let find = $state('');
	let editing = $state.raw<Row | null>(null);
	let removing = $state.raw<Row | null>(null);
	const sites = usePages<Row, Order>(
		() => ['sites', find, shownState()],
		(page, signal) =>
			api.GET('/sites', {
				params: {
					query: {
						...page,
						find,
						state: shownState()
					}
				},
				signal
			}),
		'code'
	);
	const kind = (r: Row): string => SITE_KINDS.find((k) => k.value === r.kind)?.name ?? r.kind;
	const cols: Col<Row, Order>[] = [
		{ id: 'code', name: 'Site', cell: site, sort: (r) => r.code },
		{ id: 'kind', name: 'Kind', text: kind, sort: kind, minor: true },
		{
			id: 'region',
			name: 'Region',
			text: (r) => r.region?.name ?? 'None',
			sort: (r) => r.region?.name
		},
		{
			id: 'behind',
			name: 'DMZ or VPN at',
			text: (r) => (r.behind ?? []).map((g) => g.name).join(', '),
			sort: (r) => r.behind?.[0]?.name,
			minor: true
		},
		{
			id: 'routers',
			name: 'Routers',
			text: (r) => count(r.routers),
			sort: (r) => r.routers,
			right: true
		},
		{
			id: 'ranges',
			name: 'Ranges',
			text: (r) => count(r.ranges),
			sort: (r) => r.ranges,
			right: true
		},
		{
			id: 'map',
			name: 'On the map',
			text: (r) => (r.latitude == null ? 'No' : 'Yes'),
			minor: true
		},
		{ id: 'source', name: 'From', text: (r) => r.source, sort: (r) => r.source, minor: true },
		{ id: 'do', name: 'Do', cell: act }
	];
</script>

{#snippet site(r: Row)}
	<a href={linkTo({ kind: 'site', id: String(r.id) })}>{r.code}</a>
	{#if !r.enabled}<Badge tone="neutral" text="Disabled" />{/if}
	<small class="second">{r.name}</small>
{/snippet}
{#snippet act(r: Row)}<Acts
		name={r.code}
		onchange={() => (editing = r)}
		ondelete={() => (removing = r)}
	/>{/snippet}

<Listing
	title="Sites"
	ask={sites}
	{cols}
	key={(r) => String(r.id)}
	nothing={find ? `No site has "${find}" in it.` : 'No site yet. Add one, or import a file.'}
>
	{#snippet filters()}
		<Find label="Find a site" bind:value={find} />
		<Filter label="Show" name="state" options={KEEPERS} />
		<a class="quiet" href={rooted('/admin/imports?kind=sites')}>Import a file</a>
	{/snippet}
</Listing>
{#if adding}<SiteForm onclose={() => (adding = false)} />{/if}
{#if editing}<SiteForm site={editing} onclose={() => (editing = null)} />{/if}
{#if removing}
	{const r = $derived(removing)}
	<Remove
		name={r.code}
		onclose={() => (removing = null)}
		send={() =>
			api.DELETE('/sites/{id}', {
				params: { path: { id: r.id }, query: { revision: r.revision } }
			})}
	/>
{/if}
