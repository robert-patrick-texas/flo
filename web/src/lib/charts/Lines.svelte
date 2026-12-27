<svelte:options namespace="svg" />

<script module lang="ts">
	import type { Values } from './series.ts';
	export interface Line {
		name: string;
		values: Values;
		/** A thin line without a fill, such as the peak above the mean. */
		thin?: boolean;
	}
</script>

<script lang="ts">
	/** The lines of a small chart. A gap stays open. */
	import { linesOf } from './lines.ts';

	interface Props {
		lines: readonly Line[];
		x: (i: number) => number;
		y: (v: number) => number;
	}
	let { lines, x, y }: Props = $props();
</script>

{#each lines as l (l.name)}
	{#each linesOf(l.values, x, y) as p (p.from)}
		{#if !l.thin}<path class="under" d={p.area} />{/if}
		<path class={{ line: true, thin: l.thin }} d={p.line} />
	{/each}
{/each}

<style>
	.line {
		fill: none;
		stroke: var(--flow-in);
		stroke-width: 1.75;
		stroke-linejoin: round;
	}
	.thin {
		stroke: var(--ink-muted);
		stroke-width: 1;
	}
	.under {
		fill: color-mix(in srgb, var(--flow-in) 16%, transparent);
	}
</style>
