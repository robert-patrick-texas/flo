<script lang="ts">
	/** The sites on a map as large as its place allows, and beside it the busiest ones, where there is room. */
	import { LAND } from '../charts/albers.ts';
	import RankBars from '../charts/RankBars.svelte';
	import { ranked, restWords } from '../charts/series.ts';
	import type { Look } from '../dashboards/looks.ts';
	import MapView from '../dashboards/MapView.svelte';
	import QueryPanel from '../dashboards/QueryPanel.svelte';
	import { plural } from '../format.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { useWallSites } from './data.ts';
	import type { Box } from './layout.ts';

	let { box, look }: { box: Box; look: Look } = $props();
	/** The title and the edges of a panel, the key below the map, and the sentence of Both.svelte. */
	const AROUND = 116;
	const LIST = 290;
	const ROW = 27;
	const places = useWallSites();
	const high = $derived(box.h - AROUND);
	const width = $derived(Math.min(box.w - 32, (high * LAND.width) / LAND.height));
	const list = $derived(box.w - 32 - width >= LIST);
	/** So many rows fit beside the map. */
	const fit = $derived(Math.max(1, Math.floor(high / ROW)));
</script>

<QueryPanel panel={box.panel} {look} height={high}>
	{#snippet draw(a)}
		<div class="both">
			<div class="map" style:width="{width}px">
				<MapView answer={a} wall={places} names={Math.round(width / 40)} />
			</div>
			{#if list}
				<div class="list">
					<RankBars
						rows={ranked(a).slice(0, fit)}
						measure={a.measure}
						rest={a.rows.length > fit
							? `${plural(a.rows.length - fit + a.rest.count, 'site')} more`
							: restWords(a)}
						picked={focus.picked('site')}
					/>
				</div>
			{/if}
		</div>
	{/snippet}
</QueryPanel>

<style>
	.both {
		display: flex;
		flex: 1;
		gap: 24px;
		justify-content: center;
		min-height: 0;
	}
	.map {
		display: flex;
	}
	.list {
		flex: 1;
		min-width: 0;
	}
</style>
