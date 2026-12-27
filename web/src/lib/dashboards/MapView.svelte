<script lang="ts">
	/** The sites of a ranking on the map. */
	import { api, type Schema } from '../api/client.ts';
	import { useGet, type Answer, type Asked } from '../ask/ask.ts';
	import { mapSites } from '../charts/map.ts';
	import SiteMap from '../charts/SiteMap.svelte';
	import Said from '../frame/Said.svelte';
	import { troubleOf } from '../frame/states.ts';
	import Waiting from '../frame/Waiting.svelte';
	import { focus } from '../state/focus.svelte.ts';
	import { trafficOf } from './draw.ts';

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
</script>

{#if places.error}
	<Said trouble={troubleOf(places.error)} again={() => void places.refetch()} />
{:else if !sites}<Waiting />
{:else}
	<div class="map">
		<SiteMap
			sites={mapSites(sites, trafficOf(answer))}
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
