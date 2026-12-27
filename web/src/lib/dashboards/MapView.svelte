<script lang="ts">
	/** The sites of a ranking on the map. */
	import { api } from '../api/client.ts';
	import { useGet, type Answer } from '../ask/ask.ts';
	import SiteMap from '../charts/SiteMap.svelte';
	import { whole } from '../format.ts';
	import Said from '../frame/Said.svelte';
	import { troubleOf } from '../frame/states.ts';
	import Waiting from '../frame/Waiting.svelte';
	import { focus } from '../state/focus.svelte.ts';

	let { answer, zoom = $bindable(1) }: { answer: Answer; zoom?: number } = $props();
	const MOST = 1000;
	const places = useGet(
		() => ['sites', 'all'],
		(signal) => api.GET('/sites', { params: { query: { limit: MOST } }, signal })
	);
	const value = $derived(
		new Map(answer.rows.map((r) => [r.key[0]?.id ?? '', whole(r, answer.measure)]))
	);
	/** A site without a row sent nothing. That is only known when no row was cut and no data is missing. */
	const without = $derived(
		answer.rest.count === 0 && answer.info.coverage.status === 'complete' ? 0 : null
	);
</script>

{#if places.error}
	<Said trouble={troubleOf(places.error)} again={() => void places.refetch()} />
{:else if !places.data}<Waiting />
{:else}
	<div class="map">
		<SiteMap
			sites={places.data.items.map((s) => ({
				id: String(s.id),
				name: s.code,
				detail: s.name,
				kind: s.kind,
				internet: s.kind === 'gateway',
				longitude: s.longitude,
				latitude: s.latitude,
				value: value.get(String(s.id)) ?? (value.has(String(s.id)) ? null : without)
			}))}
			measure={answer.measure}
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
