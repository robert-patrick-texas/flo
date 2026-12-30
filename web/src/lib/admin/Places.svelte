<script lang="ts">
	/** Regions, or the locations inside the sites. */
	import { untrack } from 'svelte';
	import { api, type Schema } from '../api/client.ts';
	import type { Col } from '../table/DataTable.svelte';
	import Acts from './Acts.svelte';
	import Badge from './Badge.svelte';
	import Listing from './Listing.svelte';
	import { type OrderOf, type PageQuery, usePages, useSites } from './lists.ts';
	import PlaceForm from './PlaceForm.svelte';
	import Remove from './Remove.svelte';
	import { at } from '../time.ts';

	let { kind, adding = $bindable(false) }: { kind: 'region' | 'location'; adding?: boolean } =
		$props();
	type Row = Schema['Region'] | Schema['Location'];
	type OfRegions = OrderOf<'/regions'>;
	type OfLocations = OrderOf<'/locations'>;
	const isRegion = $derived(kind === 'region');
	let editing = $state.raw<Row | null>(null);
	let removing = $state.raw<Row | null>(null);
	const sites = useSites();
	const all = { state: 'all' } as const;
	const places = usePages<Row, OfRegions | OfLocations>(
		() => [untrack(() => kind) + 's'],
		(page, signal) =>
			kind === 'region'
				? api.GET('/regions', {
						params: { query: { ...(page as PageQuery<OfRegions>), ...all } },
						signal
					})
				: api.GET('/locations', {
						params: { query: { ...(page as PageQuery<OfLocations>), ...all } },
						signal
					}),
		'name'
	);
	/** A region has its code, and a location its site. */
	const second = (r: Row): string =>
		'site_id' in r
			? (sites.data?.items.find((s) => s.id === r.site_id)?.code ?? `Site ${r.site_id}`)
			: ('code' in r && r.code) || 'None';
	const cols: Col<Row, OfRegions | OfLocations>[] = $derived([
		{ id: 'name', name: isRegion ? 'Region' : 'Location', cell: name, sort: (r: Row) => r.name },
		isRegion
			? { id: 'code', name: 'Code', text: second, sort: (r: Row) => ('code' in r ? r.code : null) }
			: { id: 'site', name: 'Site', text: second, sort: second },
		{
			id: 'updated_at',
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
