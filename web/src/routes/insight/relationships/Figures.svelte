<svelte:options namespace="svg" />

<script lang="ts">
	/** The figures in the cells of a matrix that has room for them. */
	import { amount, type Measure } from '#lib/format.ts';
	import type { Grid } from '#lib/charts/series.ts';

	interface Props {
		value: Grid['value'];
		measure: Measure;
		/** Where the first cell begins, and how large each one is. */
		edge: number;
		size: number;
		tall: number;
		off: (r: number, c: number) => boolean;
		step: (r: number, c: number) => number;
	}
	let { value, measure, edge, size, tall, off, step }: Props = $props();
</script>

{#each value as row, r (r)}
	{#each row as v, c (c)}
		{#if v}
			{const a = $derived(amount(v, measure))}
			<text
				style:fill={off(r, c) ? 'var(--ink-muted)' : `var(--heat-${step(r, c)}-on)`}
				x={edge + (c + 0.5) * size + 6}
				y={edge + (r + 0.5) * tall}
				dy=".34em"
			>
				{a.n}<tspan>{a.u[0]}</tspan>
			</text>
		{/if}
	{/each}
{/each}

<style>
	text {
		font-size: 12px;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
		text-anchor: middle;
		pointer-events: none;
	}
	tspan {
		font-size: 10px;
		font-weight: 400;
	}
</style>
