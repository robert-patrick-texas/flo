<script lang="ts">
	/** The ranges that flow records get, with the source of each value. */
	import { api, type Schema } from '../api/client.ts';
	import { words } from '../format.ts';
	import { linkTo } from '../links.ts';
	import { focus } from '../state/focus.svelte.ts';
	import type { Col } from '../table/DataTable.svelte';
	import Badge from './Badge.svelte';
	import Filter from './Filter.svelte';
	import Find from './Find.svelte';
	import Listing from './Listing.svelte';
	import { addressOrder, choices, type OrderOf, siteName, usePages, useSites } from './lists.ts';
	import { whoSays } from './words.ts';

	type Row = Schema['Range'];
	type Order = OrderOf<'/ranges'>;
	let find = $state('');
	const sites = useSites();
	const site = $derived(Number(focus.option('site')) || undefined);
	const quiet = $derived(focus.option('quiet') === '1');
	const ranges = usePages<Row, Order>(
		() => ['ranges', find, site, quiet],
		(page, signal) =>
			api.GET('/ranges', {
				params: {
					query: { ...page, find, ...(site ? { site } : {}), ...(quiet ? { quiet } : {}) }
				},
				signal
			}),
		''
	);
	const cols: Col<Row, Order>[] = [
		{ id: 'prefix', name: 'Range', cell: prefix, sort: (r) => addressOrder(r.prefix) },
		{
			id: 'site',
			name: 'Site',
			text: (r) => r.site.name,
			href: (r) => linkTo(r.site),
			sort: (r) => r.site.name
		},
		{
			id: 'organization',
			name: 'Organization',
			text: (r) => r.organization?.name ?? 'None',
			sort: (r) => r.organization?.name
		},
		{ id: 'class', name: 'Is', cell: is, sort: (r) => `${r.class} ${r.scope}` },
		{ id: 'sources', name: 'Who says it', text: (r) => whoSays(r.sources), minor: true },
		{
			id: 'bytes_day',
			name: 'Past day',
			text: (r) => words(r.bytes_day, 'bytes'),
			sort: (r) => r.bytes_day,
			right: true
		}
	];
</script>

{#snippet prefix(r: Row)}
	{r.prefix}
	{#if !r.rebuilt}<Badge tone="attention" text="Older flows not yet" />{/if}
	{#if r.label}<small class="second">Label {r.label.name}</small>{/if}
{/snippet}
{#snippet is(r: Row)}
	{[r.class, r.scope].filter(Boolean).join(', ')}
	<small class="second">
		{[r.function, ...Object.entries(r.tags).map(([k, v]) => `${k}=${String(v)}`)]
			.filter(Boolean)
			.join(', ')}
	</small>
{/snippet}

<Listing
	title="Ranges in force"
	ask={ranges}
	{cols}
	key={(r) => `${r.prefix} ${r.number}`}
	nothing={find || site
		? 'No range matches.'
		: quiet
			? 'Every range had traffic in the kept records.'
			: 'No range yet. Import a file, or add a source.'}
>
	{#snippet filters()}
		<Find label="Find a range or an address" bind:value={find} />
		<Filter label="Site" name="site" options={choices(sites.data, siteName, 'Any')} />
		<Filter
			label="Only"
			name="quiet"
			options={[
				{ value: '', name: 'All of them' },
				{ value: '1', name: 'Those without traffic' }
			]}
		/>
	{/snippet}
</Listing>
