<script lang="ts">
	/**
	 * Traffic over time: inbound above the line, outbound below it, on one scale. Or two charts on one time axis, or
	 * one direction, or both added up. The pointer or the arrow keys show one moment, and the readout beside it says it.
	 */
	import { HOUR } from '../time.ts';
	import Dragged from './Dragged.svelte';
	import FlowSide from './FlowSide.svelte';
	import { chosen, peakSpot, saying, timesOf } from './labels.ts';
	import { motion } from './motion.svelte.ts';
	import { adds, grabs, keyUnder } from './pick.ts';
	import type { Band, Series } from './series.ts';
	import { modeOf, sides, type Mode } from './stack.ts';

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
		/** The band under the pointer, here or in the key. */
		over?: string | null;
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
		over = $bindable(null),
		at = $bindable(null),
		live = false,
		gap,
		most = 22,
		onpick,
		onrange
	}: Props = $props();

	const id = $props.id();
	const DRAG = 3; // points: a shorter move is a click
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
	const drawn = $derived(modeOf(series, mode));
	const place = (bands: readonly Band[]) =>
		sides(bands, n, drawn, split, top, bottom, height < 320 ? 5 : 8);
	const all = $derived(place(moving.bands));
	/** Where the bands come to rest: the words stand there from the start. */
	const rest = $derived(place(series.bands));
	const frame = $derived({ x, x0, x1, size });
	const times = $derived(timesOf(series, frame));
	const peak = $derived(live || width < 520 || n === 0 ? null : peakSpot(series, rest, frame));

	/** After a zoom the points are others. */
	$effect(() => void (at !== null && at >= n && (at = null)));

	const near = (e: PointerEvent): number => {
		const box = (e.currentTarget as Element).getBoundingClientRect();
		const i = Math.round(((e.clientX - box.left - x0) / (x1 - x0)) * (n - 1));
		return Math.max(0, Math.min(n - 1, i));
	};
	function choose(a: number, b: number): void {
		const part = chosen(series, a, b);
		onrange?.(part.from, part.to);
	}
	/** A finger has no hover, so it only reads: the moment that it touches stays on show. */
	function down(e: PointerEvent): void {
		at = near(e);
		(e.currentTarget as SVGElement).focus({ preventScroll: true });
		if (e.pointerType !== 'touch' && grabs(e)) from = at;
	}
	const leave = (): void => void (at = from = over = null);
	function up(e: PointerEvent): void {
		if (e.button !== 0 || from === null) return;
		const b = near(e);
		if (Math.abs(b - from) >= DRAG) choose(from, b);
		else {
			const under = keyUnder(e);
			const band = series.bands.find((s) => s.key === under);
			if (band && band.key !== 'other' && band.key !== 'total')
				onpick?.(band.key, band.name, adds(e));
		}
		from = null;
	}
	function key(e: KeyboardEvent): void {
		pressed = false;
		const hour = Math.max(1, Math.round(HOUR / series.step));
		const by = { ArrowLeft: -1, ArrowRight: 1, PageDown: -hour, PageUp: hour, Home: -n, End: n }[
			e.key
		];
		if (by !== undefined) {
			const was = at ?? n - 1;
			if (e.shiftKey) from ??= was;
			else from = null;
			at = Math.max(0, Math.min(n - 1, was + by));
		} else if (e.key === 'Enter' && from !== null && at !== null) {
			if (from !== at) choose(from, at);
			from = null;
		} else if (e.key === 'Escape' && (at !== null || from !== null)) {
			at = from = null;
		} else return;
		e.preventDefault();
	}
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
		aria-valuetext={saying(series, all, at, from)}
		tabindex="0"
		onblur={() => ((pressed = false), leave())}
		onpointermove={(e) => ((at = near(e)), (over = keyUnder(e) ?? null))}
		onpointerleave={(e) => e.pointerType !== 'touch' && leave()}
		onpointercancel={leave}
		onpointerdown={(e) => ((pressed = true), down(e))}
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
		{#each all as side, k (side.dir)}
			<FlowSide
				{series}
				{side}
				bands={moving.bands}
				rest={rest[k] ?? side}
				moves={moving.moves}
				{x}
				{x0}
				{x1}
				{size}
				picked={at === null && over ? [...picked, over] : picked}
				{id}
				first={k === 0 || split}
				gap={gap ?? ''}
				most={width < 520 ? 14 : most}
				slide={moving.slide}
				keep={peak?.box ?? null}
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
			<Dragged {...frame} {series} {from} to={at} {top} {bottom} />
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
	/* The words of FlowSide.svelte too. */
	.plot :global(.tick) {
		fill: var(--ink-muted);
		font-size: calc(11.5px * var(--s));
		font-variant-numeric: tabular-nums;
	}
	.plot .tick.strong {
		fill: var(--ink-secondary);
		font-weight: 600;
	}
	.plot :global(.side) {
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
	:is(.cursor, .dot) {
		pointer-events: none;
	}
	.cursor {
		stroke: var(--ink);
		stroke-width: 1px;
	}
	.dot {
		fill: var(--ink);
		stroke: var(--surface);
		stroke-width: calc(2px * var(--s));
	}
</style>
