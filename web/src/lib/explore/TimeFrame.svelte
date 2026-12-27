<script lang="ts">
	/**
	 * What every time chart of Explore stands in: the time below it, and one way to read a moment, by the pointer, a finger or the
	 * arrows.
	 */
	import type { Snippet } from 'svelte';
	import { timesOf } from '../charts/labels.ts';
	import type { Series } from '../charts/series.ts';
	import { reached, under } from './reading.ts';

	export interface Across {
		/** Where a point stands. */
		x: (i: number) => number;
		x0: number;
		x1: number;
	}
	interface Props {
		/** The chart is about its times. */
		series: Series;
		label: string;
		/** The moment in words. */
		saying: string;
		height: number;
		at: number | null;
		/** The pattern of a gap is `{id}-none`, and `{id}-clip` keeps bands inside. */
		id: string;
		children: Snippet<[Across]>;
	}
	let { series, label, saying, height, at = $bindable(), id, children }: Props = $props();
	const X0 = 46;
	let width = $state(900);
	const n = $derived(series.n);
	const x1 = $derived(Math.max(X0 + 1, width - 4));
	const x = $derived((i: number) => X0 + (i / Math.max(1, n - 1)) * (x1 - X0));
	const times = $derived(timesOf(series, { x, x0: X0, x1, size: 1 }));
	const move = (e: PointerEvent): void => void (at = under(e, { x0: X0, x1, n }));
	function key(e: KeyboardEvent): void {
		const to = reached(e, at, n);
		if (to !== undefined) at = to;
	}
	$effect(() => void (at !== null && at >= n && (at = null)));
</script>

<div class="plot" bind:clientWidth={width} style:height="{height}px">
	<svg
		{width}
		{height}
		role="slider"
		tabindex="0"
		aria-label="{label}. Arrows move in time."
		aria-valuemin={0}
		aria-valuemax={Math.max(0, n - 1)}
		aria-valuenow={at ?? Math.max(0, n - 1)}
		aria-valuetext={saying}
		onpointermove={move}
		onpointerdown={move}
		onpointerleave={(e) => e.pointerType !== 'touch' && (at = null)}
		onblur={() => (at = null)}
		onkeydown={key}
	>
		<defs>
			<clipPath id="{id}-clip"><rect x={X0} width={x1 - X0} {height} /></clipPath>
			<pattern
				id="{id}-none"
				width="7"
				height="7"
				patternUnits="userSpaceOnUse"
				patternTransform="rotate(-45)"
			>
				<line y2="7" class="hatch" />
			</pattern>
		</defs>
		{#each times as t (t.at)}
			<line class="mark" x1={t.x} x2={t.x} y1={height - 22} y2={height - 18} />
			<text class="tick" x={t.x} y={height - 5} text-anchor={t.x < X0 + 20 ? 'start' : 'middle'}>
				{t.text}
			</text>
		{/each}
		{@render children({ x, x0: X0, x1 })}
	</svg>
</div>

<style>
	.plot {
		position: relative;
		--s: 1;
		--edge-line: 0.75px;
	}
	svg {
		position: absolute;
		inset: 0;
		display: block;
		overflow: visible;
		cursor: crosshair;
		touch-action: pan-y;
	}
	svg:focus-visible {
		outline: 2px solid var(--focus-ring);
		outline-offset: 4px;
		border-radius: 4px;
	}
	.plot :global(.tick) {
		fill: var(--ink-muted);
		font-size: 11.5px;
		font-variant-numeric: tabular-nums;
	}
	.plot :global(.side) {
		fill: var(--ink-secondary);
		font-size: 12px;
		font-weight: 600;
		paint-order: stroke;
		stroke: var(--surface);
		stroke-width: 4px;
		stroke-linejoin: round;
		pointer-events: none;
	}
	.plot :global(.cursor) {
		stroke: var(--ink);
		pointer-events: none;
	}
	.mark {
		stroke: var(--chart-axis);
	}
	.hatch {
		stroke: var(--ink-muted);
		stroke-width: 1.6px;
	}
</style>
