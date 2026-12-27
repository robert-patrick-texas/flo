<script lang="ts">
	/** What the colors and the signs of a heatmap mean. */
	import { words, type Measure } from '../format.ts';
	import type { Heat } from './heat.ts';
	import { UNSEEN } from './known.ts';

	interface Props {
		/** Missing: each row has a scale of its own. */
		heat?: Heat | undefined;
		measure?: Measure;
		/** Says what a hatch is. */
		hatch?: boolean;
		/** Says what an empty cell is. */
		empty?: boolean;
		/** Says what a plain cell is. */
		plain?: boolean;
	}
	let {
		heat,
		measure = 'bits_per_second',
		hatch = false,
		empty = false,
		plain = false
	}: Props = $props();
</script>

<p>
	<span>{heat ? `Low, ${words(heat.low, measure)}` : 'Low'}</span><span class="ramp">
		{#each [1, 2, 3, 4, 5, 6, 7, 8, 9] as n (n)}<i style:background="var(--heat-{n})"></i>{/each}
	</span>
	<span>{heat ? `High, ${words(heat.high, measure)}` : 'High in its row'}</span>
	{#if heat?.times}<span>Each color is {+heat.times.toPrecision(2)} times the one before</span>{/if}
	{#if hatch}<span><i class="hatched"></i> no data</span>{/if}
	{#if empty}<span>Empty: {UNSEEN}</span>{/if}
	{#if plain}<span><i class="plain"></i> nothing</span>{/if}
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
	.plain {
		border: 1px solid var(--border);
		background: var(--surface-alt);
	}
	.rank {
		margin-left: auto;
	}
</style>
