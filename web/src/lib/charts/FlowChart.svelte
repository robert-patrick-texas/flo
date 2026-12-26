<script lang="ts">
	/**
	 * Traffic over time: inbound above the line, outbound below it, on one scale. Or two charts on one time axis, or
	 * one direction, or both added up. The pointer or the arrow keys show one moment, and the readout beside it says it.
	 */
	import { words } from '../format.ts';
	import { period, ticks, when } from '../time.ts';
	import FlowSide from './FlowSide.svelte';
	import { peakSpot } from './labels.ts';
	import { motion } from './motion.svelte.ts';
	import type { Series } from './series.ts';
	import { sides, valuesOf, type Mode } from './stack.ts';

	interface Props {
		series: Series;
		label: string;
		mode?: Mode;
		/** Two charts, one above the other, each on its own scale. */
		split?: boolean;
		height?: number;
		/** The size of words and lines: 1 on a desk, about 1.6 on a wall. */
		size?: number;
		picked?: readonly string[];
		/** The point under the pointer. */
		at?: number | null;
		/** Marks the newest point, for a wall. */
		live?: boolean;
		/** What is missing and when, beside the hatch. */
		gap?: string;
		/** The largest size of a name in its band, before `size`. */
		most?: number;
		onpick?: (key: string, name: string, add: boolean) => void;
		/** Chosen by dragging, or with Shift and the arrows: two times. */
		onrange?: (from: number, to: number) => void;
	}
	let {
		series,
		label,
		mode = 'both',
		split = false,
		height = 372,
		size = 1,
		picked = [],
		at = $bindable(null),
		live = false,
		gap,
		most = 22,
		onpick,
		onrange
	}: Props = $props();

	const id = $props.id();
	const LEAST_POINTS = 3;
	let width = $state(900);
	/** Where a drag, or a choice with Shift, began. */
	let from = $state<number | null>(null);
	/** The ring is for the keyboard: a press of the pointer does not draw it. */
	let pressed = $state(false);

	const n = $derived(series.n);
	const x0 = $derived(42 * size);
	const x1 = $derived(Math.max(x0 + 1, width - (live ? 14 * size : 4)));
	const top = $derived(24 * size);
	const bottom = $derived(height - 22 * size);
	const moving = motion(
		() => series,
		() => x1 - x0
	);
	const x = $derived((i: number) => x0 + (i / Math.max(1, n - 1)) * (x1 - x0));
	const all = $derived(sides(moving.bands, n, mode, split, top, bottom, height < 320 ? 5 : 8));
	const end = $derived(series.start + Math.max(1, n - 1) * series.step);
	const times = $derived(
		ticks(series.start, end, Math.max(2, Math.floor((x1 - x0) / (96 * size))))
			.map((t) => ({ ...t, x: x0 + ((t.at - series.start) / (end - series.start)) * (x1 - x0) }))
			.filter((t) => t.x < x1 - 18 * size)
	);
	const peak = $derived(
		live || width < 520 || n === 0 ? null : peakSpot(series, all, { x, x0, x1, size })
	);

	const near = (e: PointerEvent): number => {
		const box = (e.currentTarget as Element).getBoundingClientRect();
		const i = Math.round(((e.clientX - box.left - x0) / (x1 - x0)) * (n - 1));
		return Math.max(0, Math.min(n - 1, i));
	};
	function choose(a: number, b: number): void {
		const [lo, hi] = [Math.min(a, b), Math.max(a, b)];
		if (hi - lo >= LEAST_POINTS)
			onrange?.(series.start + lo * series.step, series.start + (hi + 1) * series.step);
	}
	function up(e: PointerEvent): void {
		const b = near(e);
		const moved = from !== null && Math.abs(b - from) >= LEAST_POINTS;
		if (moved && from !== null) choose(from, b);
		else {
			const hit = document
				.elementsFromPoint(e.clientX, e.clientY)
				.find((el) => el instanceof SVGPathElement && el.dataset['key'] !== undefined);
			const band = series.bands.find((s) => s.key === (hit as SVGPathElement)?.dataset['key']);
			if (band && band.key !== 'other' && band.key !== 'total')
				onpick?.(band.key, band.name, e.shiftKey || e.ctrlKey || e.metaKey);
		}
		from = null;
	}
	function key(e: KeyboardEvent): void {
		pressed = false;
		const hour = Math.max(1, Math.round(3_600_000 / series.step));
		const by = { ArrowLeft: -1, ArrowRight: 1, PageDown: -hour, PageUp: hour, Home: -n, End: n }[
			e.key
		];
		if (by !== undefined) {
			const was = at ?? n - 1;
			if (e.shiftKey) from ??= was;
			else from = null;
			at = Math.max(0, Math.min(n - 1, was + by));
		} else if (e.key === 'Enter' && from !== null && at !== null) {
			choose(from, at);
			from = null;
		} else if (e.key === 'Escape' && (at !== null || from !== null)) {
			at = from = null;
		} else return;
		e.preventDefault();
	}
	const say = $derived.by(() => {
		if (at === null) return 'Average of the period';
		const time = when(series.start + at * series.step);
		const values = all.map((s) => {
			const v = valuesOf(series.total, s.dir)[at ?? 0];
			return words(v, series.measure) + (s.dir === 'sum' ? '' : ` ${s.dir}`);
		});
		if (from !== null && from !== at)
			return `${period(series.start + Math.min(from, at) * series.step, series.start + Math.max(from, at) * series.step, false)} chosen. Enter shows it.`;
		return `${time}: ${values.join(', ')}`;
	});
</script>

<div
	class="plot"
	bind:clientWidth={width}
	style:height="{height}px"
	style:--s={size}
	style:--edge-line="{width < 520 ? 0.5 : size}px"
>
	<svg
		class={{ pressed, can: onpick !== undefined }}
		{width}
		{height}
		role="slider"
		aria-label="{label}. Arrows move in time{onrange
			? ', Shift and arrows choose a period, Enter shows it'
			: ''}."
		aria-valuemin={0}
		aria-valuemax={Math.max(0, n - 1)}
		aria-valuenow={at ?? Math.max(0, n - 1)}
		aria-valuetext={say}
		tabindex="0"
		onblur={() => ((pressed = false), (from = null), (at = null))}
		onpointermove={(e) => (at = near(e))}
		onpointerleave={() => ((at = null), (from = null))}
		onpointerdown={(e) => ((from = near(e)), (pressed = true))}
		onpointerup={up}
		onkeydown={key}
	>
		<defs>
			<clipPath id="{id}-clip">
				<rect x={x0} width={x1 - x0} {height} />
			</clipPath>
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
			<line
				class={t.day ? 'day' : 'tickmark'}
				x1={t.x}
				x2={t.x}
				y1={t.day ? top - 12 * size : bottom}
				y2={bottom + 4}
			/>
			<text
				class={['tick', { strong: t.day }]}
				x={t.x}
				y={height - 5 * size}
				text-anchor={t.x < x0 + 20 * size ? 'start' : 'middle'}
			>
				{t.text}
			</text>
		{/each}
		{#each all as side (side.dir)}
			<FlowSide
				{series}
				{side}
				bands={moving.bands}
				{x}
				{x0}
				{x1}
				{size}
				{picked}
				{id}
				gap={gap ?? ''}
				most={width < 520 ? 14 : most}
				slide={moving.slide}
				keep={at === null && peak ? peak.box : null}
			/>
		{/each}
		{#if peak && at === null}
			<circle class="dot" cx={peak.x} cy={peak.y} r="3.5" />
			<text
				class="side"
				x={peak.x + (peak.left ? -9 : 9)}
				y={peak.y - 5}
				text-anchor={peak.left ? 'end' : 'start'}
			>
				{peak.text}
			</text>
		{/if}
		{#if from !== null && at !== null && from !== at}
			<rect
				class="drag"
				x={x(Math.min(from, at))}
				width={Math.abs(x(at) - x(from))}
				y={top}
				height={bottom - top}
			/>
		{/if}
		{#if at !== null && n > 0}
			<line class="cursor" x1={x(at)} x2={x(at)} y1={top - 8 * size} y2={bottom} />
		{/if}
	</svg>
</div>

<style>
	.plot {
		position: relative;
		min-width: 0;
	}
	svg {
		display: block;
		position: absolute;
		inset: 0;
		cursor: crosshair;
		touch-action: pan-y;
		overflow: visible;
		user-select: none;
	}
	svg:focus-visible {
		outline: 2px solid var(--focus-ring);
		outline-offset: 4px;
		border-radius: 4px;
	}
	svg.pressed {
		outline: none;
	}
	.day {
		stroke: var(--edge-control);
		stroke-dasharray: 1 3;
	}
	.tickmark {
		stroke: var(--chart-axis);
	}
	.tick {
		fill: var(--ink-muted);
		font-size: calc(11.5px * var(--s));
		font-variant-numeric: tabular-nums;
	}
	.tick.strong {
		fill: var(--ink-secondary);
		font-weight: 600;
	}
	.side {
		fill: var(--ink-secondary);
		font-size: calc(12px * var(--s));
		font-weight: 600;
		paint-order: stroke;
		stroke: var(--surface);
		stroke-width: 4px;
		stroke-linejoin: round;
		pointer-events: none;
	}
	.hatch {
		stroke: var(--ink-muted);
		stroke-width: 1.6px;
	}
	.cursor,
	.drag {
		pointer-events: none;
	}
	.cursor {
		stroke: var(--ink);
		stroke-width: 1px;
	}
	.drag {
		fill: color-mix(in srgb, var(--action) 14%, transparent);
		stroke: var(--action);
	}
	.dot {
		fill: var(--ink);
		stroke: var(--surface);
		stroke-width: calc(2px * var(--s));
		pointer-events: none;
	}
</style>
