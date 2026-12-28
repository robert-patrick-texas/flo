<script lang="ts">
	/**
	 * Values of the collector over time. A gap stays open. The pointer or the arrow keys read one moment, and the words above the
	 * chart say it.
	 */
	import Lines, { type Line } from '../charts/Lines.svelte';
	import { gridOf } from '../charts/lines.ts';
	import { textWidth } from '../charts/labels.ts';
	import Reading from '../charts/Reading.svelte';
	import { ticks, when } from '../time.ts';

	interface Props {
		label: string;
		start: number;
		/** Seconds of one point. */
		step: number;
		lines: readonly Line[];
		say: (value: number | null | undefined) => string;
		/** The words of a line of the grid. */
		mark: (value: number) => string;
		/** The top of the scale. Without it the largest value. */
		top?: number;
		/** Draws a line where it becomes a problem. */
		limit?: number;
		height?: number;
		/** The time that a person points at. Graphs that share it mark the same moment. */
		at?: number | null;
	}
	let {
		label,
		start,
		step,
		lines,
		say,
		mark,
		top,
		limit,
		height = 150,
		at = $bindable(null)
	}: Props = $props();
	const FOOT = 18;
	const HEAD = 6;
	let width = $state(400);

	const n = $derived(Math.max(0, ...lines.map((l) => l.values.length)));
	const most = $derived(top ?? Math.max(1, ...lines.flatMap((l) => l.values.map((v) => v ?? 0))));
	const grid = $derived(gridOf(most, 3).map((v) => ({ v, text: mark(v) })));
	/** The figures of the grid stand at the left of the lines. */
	const left = $derived(Math.ceil(Math.max(...grid.map((g) => textWidth(g.text, 11.5)))) + 8);
	const x = $derived((i: number) => left + (i / Math.max(1, n - 1)) * (width - left));
	const y = $derived((v: number) => HEAD + (1 - v / most) * (height - HEAD - FOOT));
	const time = $derived((i: number) => start + i * step * 1000);
	const marks = $derived(
		n > 1 ? ticks(start, time(n - 1), Math.max(2, Math.floor((width - left) / 110))) : []
	);
	/** A point stands for the time from its start to the next one, also when another period has longer steps. */
	const near = $derived(at === null ? -1 : Math.floor((at - start) / (step * 1000)));
	/** null: nobody points at a moment, or it is not in this period. */
	const spot = $derived(near >= 0 && near < n ? near : null);
	/** The newest point that is known, while nobody points at one. */
	const last = $derived(lines[0]?.values.findLastIndex((v) => v != null) ?? -1);
	const shown = $derived(spot ?? last);
	const said = $derived(
		shown < 0
			? 'no data'
			: lines.map((l) => (lines.length > 1 ? `${l.name} ` : '') + say(l.values[shown])).join(', ')
	);

	const go = (i: number): void => void (at = time(Math.max(0, Math.min(n - 1, i))));
	function point(e: PointerEvent): void {
		const box = (e.currentTarget as Element).getBoundingClientRect();
		const part = (e.clientX - box.left - left) / (box.width - left);
		go(Math.round(part * (n - 1)));
	}
	function key(e: KeyboardEvent): void {
		const by = { ArrowLeft: -1, ArrowRight: 1, PageUp: 12, PageDown: -12 }[e.key];
		if (e.key === 'Home') go(0);
		else if (e.key === 'End') go(n - 1);
		else if (by) go(shown + by);
		else return;
		e.preventDefault();
	}
</script>

<Reading {label} {said} time={shown < 0 ? '' : when(time(shown))}>
	<div
		class="chart"
		bind:clientWidth={width}
		role="slider"
		tabindex="0"
		aria-label={label}
		aria-valuemin={0}
		aria-valuemax={Math.max(0, n - 1)}
		aria-valuenow={Math.max(0, shown)}
		aria-valuetext={shown < 0 ? 'no data' : `${when(time(shown))}: ${said}`}
		onpointermove={point}
		onpointerdown={point}
		onpointerleave={(e) => e.pointerType !== 'touch' && (at = null)}
		onkeydown={key}
	>
		<svg viewBox="0 0 {width} {height}" {height} aria-hidden="true">
			{#each grid as { v, text } (v)}
				<path class="grid" d="M{left},{y(v)}H{width}" />
				<text x={left - 6} y={y(v)} dy=".35em" text-anchor="end">{text}</text>
			{/each}
			{#each marks as m (m.at)}
				{const mx = $derived(x((m.at - start) / (step * 1000)))}
				{#if mx < width - 30}<text x={mx} y={height - 4}>{m.text}</text>{/if}
			{/each}
			<Lines {lines} {x} {y} />
			{#if limit !== undefined}<path class="limit" d="M{left},{y(limit)}H{width}" />{/if}
			{#if spot !== null}
				<path class="at" d="M{x(spot)},{HEAD}V{height - FOOT}" />
				{#each lines as l (l.name)}
					{const v = $derived(l.values[spot])}
					{#if v != null}<circle cx={x(spot)} cy={y(v)} r="3.5" />{/if}
				{/each}
			{/if}
		</svg>
	</div>
</Reading>

<style>
	.chart {
		touch-action: pan-y;
	}
	svg {
		display: block;
		width: 100%;
		overflow: visible;
	}
	path {
		fill: none;
	}
	.grid {
		stroke: var(--chart-grid);
	}
	.limit {
		stroke: var(--status-critical);
		stroke-dasharray: 5 4;
	}
	.at {
		stroke: var(--ink);
	}
	circle {
		fill: var(--surface);
		stroke: var(--ink);
		stroke-width: 1.5;
	}
	text {
		fill: var(--ink-muted);
		font-size: 11.5px;
	}
</style>
