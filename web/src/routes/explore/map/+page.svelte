<script lang="ts">
	/** The map at full size, with its sites as a list. */
	import MapPanel from '#lib/explore/MapPanel.svelte';
	import RankPanel from '#lib/explore/RankPanel.svelte';
</script>

<div class="grid">
	<MapPanel span={9} height={720} />
	<RankPanel
		title="Busiest sites"
		field="near.site"
		name="Site"
		span={3}
		height={720}
		steps={[10, 25, 50, 100, 250]}
		start={25}
	/>
</div>
