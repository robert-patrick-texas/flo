<script lang="ts">
	/** The shape of a period in the space of a word. It has no scale: the figure beside it has the number. */
	import type { Values } from './series.ts';
	import { stretches } from './stack.ts';
	let {
		values,
		width = 56,
		height = 18
	}: { values: Values; width?: number; height?: number } = $props();
	const top = $derived(Math.max(1e-9, ...values.map((v) => v ?? 0)));
	const x = $derived((i: number) => ((i / Math.max(1, values.length - 1)) * width).toFixed(1));
	const y = $derived((v: number) => (height - 1 - (v / top) * (height - 3)).toFixed(1));
	/** A gap stays open. */
	const parts = $derived(
		stretches(values.length, (i) => values[i] != null).map(([a, b]) => ({
			a: x(a),
			b: x(b),
			line: Array.from(
				{ length: b - a + 1 },
				(_, i) => `${x(a + i)},${y(values[a + i] ?? 0)}`
			).join('L')
		}))
	);
</script>

<svg
	viewBox="0 0 {width} {height}"
	style:width="{width}px"
	style:height="{height}px"
	aria-hidden="true"
>
	{#each parts as p (p.a)}
		<path class="under" d="M{p.a},{height}L{p.line}L{p.b},{height}Z" />
		<path d="M{p.line}" />
	{/each}
</svg>

<style>
	svg {
		display: block;
		fill: none;
		stroke: var(--ink-muted);
	}
	.under {
		fill: color-mix(in srgb, var(--ink) 10%, transparent);
		stroke: none;
	}
</style>
