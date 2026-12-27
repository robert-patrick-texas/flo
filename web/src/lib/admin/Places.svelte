<script lang="ts">
	/** Regions, or the locations inside the sites. */
	import { untrack } from 'svelte';
	import { api, type Schema } from '../api/client.ts';
	import type { Col } from '../table/DataTable.svelte';
	import Acts from './Acts.svelte';
	import Badge from './Badge.svelte';
	import Listing from './Listing.svelte';
	import { usePages, useSites } from './lists.ts';
	import PlaceForm from './PlaceForm.svelte';
	import Remove from './Remove.svelte';
	import { at } from '../time.ts';

	let { kind, adding = $bindable(false) }: { kind: 'region' | 'location'; adding?: boolean } =
		$props();
	type Row = Schema['Region'] | Schema['Location'];
	const isRegion = $derived(kind === 'region');
	let editing = $state.raw<Row | null>(null);
	let removing = $state.raw<Row | null>(null);
	const sites = useSites();
	const places = usePages<Row>(
		() => [untrack(() => kind) + 's'],
		(page, signal) => {
			const params = { query: { ...page, state: 'all' as const } };
			return kind === 'region'
				? api.GET('/regions', { params, signal })
				: api.GET('/locations', { params, signal });
		}
	);
	/** A region has its code, and a location its site. */
	const second = (r: Row): string =>
		'site_id' in r
			? (sites.data?.items.find((s) => s.id === r.site_id)?.code ?? `Site ${r.site_id}`)
			: ('code' in r && r.code) || 'None';
	const cols: Col<Row>[] = $derived([
		{ id: 'name', name: isRegion ? 'Region' : 'Location', cell: name, sort: (r: Row) => r.name },
		{ id: 'second', name: isRegion ? 'Code' : 'Site', text: second, sort: second },
		{
			id: 'at',
			name: 'Changed',
			whole: true,
			text: (r: Row) => at(r.updated_at),
			sort: (r: Row) => r.updated_at,
			minor: true
		},
		{ id: 'do', name: 'Do', cell: act }
	]);
</script>

{#snippet name(r: Row)}{r.name}
	{#if !r.enabled}<Badge tone="neutral" text="Disabled" />{/if}{/snippet}
{#snippet act(r: Row)}<Acts
		name={r.name}
		onchange={() => (editing = r)}
		ondelete={() => (removing = r)}
	/>{/snippet}

<Listing
	title={isRegion ? 'Regions' : 'Locations'}
	ask={places}
	{cols}
	key={(r) => String(r.id)}
	order="name"
	nothing={isRegion
		? 'No region yet.'
		: 'No location yet. A location only says where in a site a router stands.'}
/>
{#if adding}<PlaceForm {kind} onclose={() => (adding = false)} />{/if}
{#if editing}<PlaceForm
		{kind}
		{...'site_id' in editing ? { location: editing } : { region: editing }}
		onclose={() => (editing = null)}
	/>{/if}
{#if removing}
	{const r = $derived(removing)}
	{const params = $derived({ path: { id: r.id }, query: { revision: r.revision } })}
	<Remove
		name={r.name}
		onclose={() => (removing = null)}
		send={() =>
			isRegion
				? api.DELETE('/regions/{id}', { params })
				: api.DELETE('/locations/{id}', { params })}
	/>
{/if}
