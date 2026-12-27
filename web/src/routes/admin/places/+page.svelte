<script lang="ts">
	/** Sites, regions, and the locations inside a site. */
	import Places from '#lib/admin/Places.svelte';
	import Sites from '#lib/admin/Sites.svelte';
	import Tabs from '#lib/admin/Tabs.svelte';
	import Title from '#lib/admin/Title.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';

	const PARTS = [
		{ value: 'sites', name: 'Sites' },
		{ value: 'regions', name: 'Regions' },
		{ value: 'locations', name: 'Locations' }
	];
	let adding = $state(false);
	const show = $derived(focus.option('show') ?? 'sites');
</script>

<Title
	title="Places"
	lead="A location is inside a site, and a site is inside a region. Reports use the region and the site."
>
	<button class="control" onclick={() => (adding = true)}>
		Add a {show === 'sites' ? 'site' : show === 'regions' ? 'region' : 'location'}
	</button>
</Title>
<Tabs options={PARTS} label="What to show" />
{#if show === 'regions'}<Places kind="region" bind:adding />
{:else if show === 'locations'}<Places kind="location" bind:adding />
{:else}<Sites bind:adding />{/if}
