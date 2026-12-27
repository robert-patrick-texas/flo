<script lang="ts">
	/**
	 * One line against its rate, each way by itself: the full height is the rate, so the picture shows how full it was. In
	 * and out are two charts on one time axis, because each way has the whole rate.
	 */
	import FlowSide from '../charts/FlowSide.svelte';
	import { NEARLY } from '../charts/circuit.ts';
	import { timesOf } from '../charts/labels.ts';
	import type { Series } from '../charts/series.ts';
	import { sides, yOf, type Side } from '../charts/stack.ts';
	import { percent, step, words } from '../format.ts';
	import { when } from '../time.ts';

	interface Props {
		series: Series;
		label: string;
		rate: { in: number; out: number };
		/** The point under the pointer or the arrows. */
		at?: number | null;
		gap?: string;
		height?: number;
		picked?: readonly string[];
	}
	let {
		series,
		label,
		rate,
		at = $bindable(null),
		gap = '',
		height = 440,
		picked = []
	}: Props = $props();
	const id = $props.id();
	const TOP = 26;
	const BETWEEN = 34;
	const X0 = 46;
	/** Above the rate: its words, and which way this is. */
	const HEAD = 26;
	let width = $state(900);
	const x1 = $derived(Math.max(X0 + 1, width - 4));
	const x = $derived((i: number) => X0 + (i / Math.max(1, series.n - 1)) * (x1 - X0));
	const frame = $derived({ x, x0: X0, x1, size: 1 });
	const each = $derived((height - TOP - 22 - BETWEEN) / 2);

	/** The scale is the rate, and more only where the traffic was above it. */
	const scaled = $derived(
		(['in', 'out'] as const)
			.filter((d) => series.dirs.includes(d))
			.flatMap((dir, k): (Side & { rate: number })[] => {
				const top = TOP + k * (each + BETWEEN);
				const one = sides(series.bands, series.n, dir, false, top, top + each, 4)[0];
				if (!one) return [];
				const most = Math.max(rate[dir], one.max);
				const per = (each - HEAD) / most;
				const zero = top + each;
				return [{ ...one, up: true, zero, per, most, tick: step(most, 4), rate: rate[dir] }];
			})
	);
	const times = $derived(timesOf(series, frame));
	const share = (dir: 'in' | 'out', i: number): string => {
		const v = series.total[dir][i];
		return v == null ? 'no data' : `${percent(v / rate[dir])}, ${words(v, series.measure)}`;
	};
	const saying = $derived.by(() => {
		if (at === null) return 'Arrows move in time';
		const i = at;
		return `${when(series.time(i))}: ${series.dirs.map((d) => `${d} ${share(d, i)}`).join('; ')}`;
	});
	function move(e: PointerEvent): void {
		const box = (e.currentTarget as Element).getBoundingClientRect();
		const i = Math.round(((e.clientX - box.left - X0) / (x1 - X0)) * (series.n - 1));
		at = Math.max(0, Math.min(series.n - 1, i));
	}
	function key(e: KeyboardEvent): void {
		const by = { ArrowLeft: -1, ArrowRight: 1, Home: -series.n, End: series.n }[e.key];
		if (by !== undefined) at = Math.max(0, Math.min(series.n - 1, (at ?? series.n - 1) + by));
		else if (e.key === 'Escape' && at !== null) at = null;
		else return;
		e.preventDefault();
	}
	$effect(() => void (at !== null && at >= series.n && (at = null)));
</script>

<div class="plot" bind:clientWidth={width} style:height="{height}px">
	<svg
		{width}
		{height}
		role="slider"
		tabindex="0"
		aria-label="{label}. Arrows move in time."
		aria-valuemin={0}
		aria-valuemax={Math.max(0, series.n - 1)}
		aria-valuenow={at ?? Math.max(0, series.n - 1)}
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
		{#each scaled as side (side.dir)}
			<FlowSide
				{series}
				{side}
				bands={series.bands}
				{x}
				x0={X0}
				{x1}
				size={1}
				{picked}
				{id}
				{gap}
				most={18}
				slide={0}
				keep={null}
				first
			/>
			<line class="full" x1={X0} x2={x1} y1={yOf(side, side.rate)} y2={yOf(side, side.rate)} />
			<text class="side" x={x1} y={yOf(side, side.rate) - 5} text-anchor="end">
				{words(side.rate)}, the whole line
			</text>
			<line
				class="nearly"
				x1={X0}
				x2={x1}
				y1={yOf(side, side.rate * NEARLY)}
				y2={yOf(side, side.rate * NEARLY)}
			/>
			<text class="tick" x={x1} y={yOf(side, side.rate * NEARLY) - 4} text-anchor="end">80%</text>
			{#if at !== null}
				<line class="cursor" x1={x(at)} x2={x(at)} y1={side.top} y2={side.bottom} />
			{/if}
		{/each}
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
	.mark {
		stroke: var(--chart-axis);
	}
	.full {
		stroke: var(--ink);
		stroke-width: 1.5px;
	}
	.nearly {
		stroke: var(--ink-warning);
		stroke-dasharray: 5 4;
	}
	.hatch {
		stroke: var(--ink-muted);
		stroke-width: 1.6px;
	}
	.cursor {
		stroke: var(--ink);
		pointer-events: none;
	}
</style>
