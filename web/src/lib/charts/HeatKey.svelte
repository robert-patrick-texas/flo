<script lang="ts">
	/** What the colors and the signs of a heatmap mean. */
	interface Props {
		/** The amount of the highest color. Missing: each row has a scale of its own. */
		high?: string | undefined;
		/** Says what a hatch is. */
		hatch?: boolean;
	}
	let { high, hatch = false }: Props = $props();
</script>

<p>
	<span>Low</span><span class="ramp">
		{#each [1, 2, 3, 4, 5, 6, 7, 8, 9] as n (n)}<i style:background="var(--heat-{n})"></i>{/each}
	</span>
	<span>{high === undefined ? 'High in its row' : `High, ${high}`}</span>
	{#if hatch}<span><i class="hatched"></i> no data</span>{/if}
	<span class="rank"><b>1</b> to <b>5</b> mark the highest</span>
</p>

<style>
	p {
		display: flex;
		flex-wrap: wrap;
		gap: 4px 12px;
		align-items: center;
		margin: 8px 0 0;
		font-size: 12px;
		color: var(--ink-secondary);
		font-variant-numeric: tabular-nums;
	}
	.ramp {
		display: flex;
	}
	i {
		display: inline-block;
		width: 14px;
		height: 9px;
	}
	.rank {
		margin-left: auto;
	}
</style>
