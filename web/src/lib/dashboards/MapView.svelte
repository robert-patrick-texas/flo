<script lang="ts">
	/** The sites of a ranking on the map. */
	import { api, type Schema } from '../api/client.ts';
	import { useGet, type Answer, type Asked } from '../ask/ask.ts';
	import { mapSites } from '../charts/map.ts';
	import SiteMap from '../charts/SiteMap.svelte';
	import { whole } from '../format.ts';
	import Said from '../frame/Said.svelte';
	import { troubleOf } from '../frame/states.ts';
	import Waiting from '../frame/Waiting.svelte';
	import { focus } from '../state/focus.svelte.ts';

	interface Props {
		answer: Answer;
		zoom?: number;
		/** The sites of a wall: its token may not read the list of all sites. */
		wall?: Asked<Schema['WallSites']>;
		/** The most names of sites. */
		names?: number;
	}
	let { answer, zoom = $bindable(1), wall, names }: Props = $props();
	const MOST = 1000;
	const list = useGet(
		() => ['sites', 'all'],
		(signal) => api.GET('/sites', { params: { query: { limit: MOST } }, signal }),
		() => !wall
	);
	const places = $derived(wall ?? list);
	const sites = $derived(wall ? wall.data?.sites : list.data?.items);
	const amounts = $derived(
		new Map(answer.rows.map((r) => [r.key[0]?.id ?? '', whole(r, answer.measure)]))
	);
	/** A site without a row sent nothing. That is only known when no row was cut and no data is missing. */
	const without = $derived(
		answer.rest.count === 0 && answer.info.coverage.status === 'complete' ? 0 : null
	);
	const value = (id: number): number | null =>
		amounts.get(String(id)) ?? (amounts.has(String(id)) ? null : without);
</script>

{#if places.error}
	<Said trouble={troubleOf(places.error)} again={() => void places.refetch()} />
{:else if !sites}<Waiting />
{:else}
	<div class="map">
		<SiteMap
			sites={mapSites(sites, value)}
			measure={answer.measure}
			{...names ? { names } : {}}
			picked={focus.picked('site')}
			bind:zoom
			onpick={(id, name, add) => focus.toggle('site', id, name, add)}
		/>
	</div>
{/if}

<style>
	.map {
		flex: 1;
		min-height: 0;
	}
</style>
