<script module lang="ts">
	import type { Values } from '../charts/series.ts';
	export interface Line {
		name: string;
		values: Values;
		/** A thin line without a fill, such as the peak above the mean. */
		thin?: boolean;
	}
</script>

<script lang="ts">
	/**
	 * Values of the collector over time. A gap stays open. The pointer or the arrow keys read one moment, and the words above the
	 * chart say it.
	 */
	import { stretches } from '../charts/stack.ts';
	import { step as rounded } from '../format.ts';
	import { ticks, when } from '../time.ts';

	interface Props {
		label: string;
		start: number;
		/** Seconds of one point. */
		step: number;
		lines: readonly Line[];
		say: (value: number | null | undefined) => string;
		/** The top of the scale. Without it the largest value. */
		top?: number;
		/** Draws a line where it becomes a problem. */
		limit?: number;
		height?: number;
	}
	let { label, start, step, lines, say, top, limit, height = 150 }: Props = $props();
	const FOOT = 18;
	const HEAD = 6;
	let width = $state(400);
	let at = $state<number | null>(null);

	const n = $derived(Math.max(0, ...lines.map((l) => l.values.length)));
	const most = $derived(top ?? Math.max(1, ...lines.flatMap((l) => l.values.map((v) => v ?? 0))));
	const x = $derived((i: number) => (i / Math.max(1, n - 1)) * width);
	const y = $derived((v: number) => HEAD + (1 - v / most) * (height - HEAD - FOOT));
	const grid = $derived.by(() => {
		const by = rounded(most, 3);
		return Array.from({ length: Math.floor(most / by) + 1 }, (_, i) => i * by);
	});
	const time = $derived((i: number) => start + i * step * 1000);
	const marks = $derived(
		n > 1 ? ticks(start, time(n - 1), Math.max(2, Math.floor(width / 110))) : []
	);
	const drawn = $derived(
		lines.map((l) => ({
			...l,
			parts: stretches(l.values.length, (i) => l.values[i] != null).map(([a, b]) => ({
				a,
				b,
				d: Array.from(
					{ length: b - a + 1 },
					(_, i) => `${x(a + i).toFixed(1)},${y(l.values[a + i] ?? 0).toFixed(1)}`
				).join('L')
			}))
		}))
	);
	/** The newest point that is known, while nobody points at one. */
	const last = $derived(lines[0]?.values.findLastIndex((v) => v != null) ?? -1);
	const shown = $derived(Math.min(n - 1, at ?? last));
	const said = $derived(
		shown < 0
			? 'no data'
			: lines.map((l) => (lines.length > 1 ? `${l.name} ` : '') + say(l.values[shown])).join(', ')
	);

	function point(e: PointerEvent): void {
		const box = (e.currentTarget as Element).getBoundingClientRect();
		at = Math.max(0, Math.min(n - 1, Math.round(((e.clientX - box.left) / box.width) * (n - 1))));
	}
	function key(e: KeyboardEvent): void {
		const by = { ArrowLeft: -1, ArrowRight: 1, PageUp: 12, PageDown: -12 }[e.key];
		if (e.key === 'Home') at = 0;
		else if (e.key === 'End') at = n - 1;
		else if (by) at = Math.max(0, Math.min(n - 1, shown + by));
		else return;
		e.preventDefault();
	}
</script>

<figure>
	<figcaption>
		<b>{label}</b>
		<span>{said}</span>
		<small>{shown < 0 ? '' : when(time(shown))}</small>
	</figcaption>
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
			{#each grid as v (v)}<path class="grid" d="M0,{y(v)}H{width}" />{/each}
			{#each marks as m (m.at)}
				{const mx = $derived(((m.at - start) / (step * 1000) / Math.max(1, n - 1)) * width)}
				{#if mx < width - 30}<text x={mx} y={height - 4}>{m.text}</text>{/if}
			{/each}
			{#each drawn as l (l.name)}
				{#each l.parts as p (p.a)}
					{#if !l.thin}<path class="under" d="M{x(p.a)},{y(0)}L{p.d}L{x(p.b)},{y(0)}Z" />{/if}
					<path class={{ line: true, thin: l.thin }} d="M{p.d}" />
				{/each}
			{/each}
			{#if limit !== undefined}<path class="limit" d="M0,{y(limit)}H{width}" />{/if}
			{#if at !== null}
				<path class="at" d="M{x(at)},{HEAD}V{height - FOOT}" />
				{#each lines as l (l.name)}
					{const v = $derived(l.values[at])}
					{#if v != null}<circle cx={x(at)} cy={y(v)} r="3.5" />{/if}
				{/each}
			{/if}
		</svg>
	</div>
</figure>

<style>
	figure {
		min-width: 0;
		margin: 0;
	}
	figcaption {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: 0 10px;
		font-size: 13px;
		font-variant-numeric: tabular-nums;
	}
	b {
		font-weight: 600;
	}
	small {
		margin-left: auto;
		color: var(--ink-muted);
		font-size: 12px;
	}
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
	.line {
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
