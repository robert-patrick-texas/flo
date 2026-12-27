<script lang="ts">
	/** The whole period, always in view, with the part on show. The strip below it is the coverage. */
	import { HOUR, period, ticks, when } from '../time.ts';
	import { grabs } from './pick.ts';
	import { placeOf, type Series } from './series.ts';
	import { sides, stretches, yOf, area } from './stack.ts';
	import type { Part } from '../state/terms.ts';
	import { clamp, LEAST } from '../state/window.ts';

	interface Props {
		series: Series;
		/** The end of the period. */
		end: number;
		part: Part;
		/** Once for each move: at the end of a drag, or a moment after the last key. */
		onmove: (part: Part) => void;
	}
	let { series, end, part, onmove }: Props = $props();

	const H = 34;
	const AFTER_KEYS = 400;
	let width = $state(1200);
	let grab = $state<{ what: 'from' | 'to' | 'all'; x: number; part: Part } | null>(null);
	/** Where the window stands while it moves. */
	let draft = $state<Part | null>(null);
	let timer: ReturnType<typeof setTimeout> | undefined;
	const now = $derived(draft ?? part);
	/** A new answer for the same period does not end a drag. */
	const place = $derived(`${part.from}/${part.to}`);
	$effect(() => {
		void place;
		draft = null;
	});
	$effect(() => () => clearTimeout(timer));

	const start = $derived(series.time(0));
	const least = $derived(Math.min(end - start, Math.max(LEAST, series.step)));
	/** A bookmark can hold a part that a period such as "today" has left behind: it stands at the edge. */
	const x = $derived((t: number) => clamp((t - start) / Math.max(1, end - start), 0, 1) * width);
	const mid = $derived((i: number) =>
		series.n === 1 ? x(series.time(i)) : x((series.time(i) + series.time(i + 1)) / 2)
	);
	const both = $derived(sides([series.total], series.n, 'both', false, 2, H - 2, 4));
	const times = $derived(ticks(start, end, Math.max(2, Math.floor(width / 110))));
	/** Stretches with less than everything: a part is missing, all is missing, or nobody knows. */
	const low = $derived(
		(
			[
				['some', (c: number | null | undefined) => c != null && c > 0 && c < 1],
				['none', (c: number | null | undefined) => c === 0],
				['unknown', (c: number | null | undefined) => c == null]
			] as const
		).flatMap(([kind, holds]) =>
			stretches(series.n, (i) => holds(series.covered[i])).map(([a, b]) => ({
				kind,
				a: x(series.time(a)),
				b: x(series.time(b + 1))
			}))
		)
	);
	const round = (t: number): number => series.time(Math.round(placeOf(series, t)));

	function moved(what: 'from' | 'to' | 'all', p: Part, by: number): Part {
		if (what === 'from') return { ...p, from: clamp(round(p.from + by), start, p.to - least) };
		if (what === 'to') return { ...p, to: clamp(round(p.to + by), p.from + least, end) };
		const size = p.to - p.from;
		const from = clamp(round(p.from + by), start, end - size);
		return { from, to: from + size };
	}
	const take =
		(what: 'from' | 'to' | 'all') =>
		(e: PointerEvent): void => {
			if (grabs(e)) grab = { what, x: e.clientX, part: now };
		};
	function move(e: PointerEvent): void {
		if (grab) draft = moved(grab.what, grab.part, ((e.clientX - grab.x) / width) * (end - start));
	}
	function drop(): void {
		if (grab && draft) onmove(draft);
		grab = null;
	}
	const key =
		(what: 'from' | 'to') =>
		(e: KeyboardEvent): void => {
			const hour = Math.max(HOUR, series.step);
			const by = {
				ArrowLeft: -series.step,
				ArrowRight: series.step,
				PageDown: -hour,
				PageUp: hour,
				Home: start - end,
				End: end - start
			}[e.key];
			if (by === undefined) return;
			e.preventDefault();
			draft = moved(what, now, by);
			clearTimeout(timer);
			timer = setTimeout(() => draft && onmove(draft), AFTER_KEYS);
		};
</script>

<div class="slider" role="group" aria-label="Part of the period: {period(now.from, now.to)}">
	<div class="in" bind:clientWidth={width}>
		<svg {width} height={H + 22} aria-hidden="true">
			{#each both as s (s.dir)}
				<path
					class={s.dir}
					d={area(s.edges[0] ?? { lo: [], hi: [] }, s.runs, mid, (v) => yOf(s, v))}
				/>
			{/each}
			<line class="zero" x2={width} y1={both[0]?.zero} y2={both[0]?.zero} />
			<rect class={series.n > 0 && end > start ? 'ok' : 'unknown'} y={H + 1} {width} height="3" />
			{#each low as z, i (i)}
				<rect class={z.kind} x={z.a} width={Math.max(3, z.b - z.a)} y={H} height="5" />
			{/each}
			{#each times as t (t.at)}
				<text
					class={{ day: t.day }}
					x={x(t.at)}
					y={H + 18}
					text-anchor={x(t.at) < 24 ? 'start' : x(t.at) > width - 24 ? 'end' : 'middle'}
				>
					{t.text}
				</text>
			{/each}
			<rect class="shade" width={Math.max(0, x(now.from))} height={H} />
			<rect class="shade" x={x(now.to)} width={Math.max(0, width - x(now.to))} height={H} />
		</svg>
		<!-- The two grips do the same for the keyboard. -->
		<!-- svelte-ignore a11y_no_static_element_interactions -->
		<div
			class="window"
			style:left="{x(now.from)}px"
			style:width="{x(now.to) - x(now.from)}px"
			onpointerdown={take('all')}
			onpointermove={move}
			onpointerup={drop}
			onpointercancel={drop}
			ondblclick={() => onmove({ from: start, to: end })}
		></div>
		{#each ['from', 'to'] as const as what (what)}
			<div
				class="grip"
				role="slider"
				tabindex="0"
				aria-label={what === 'from' ? 'Start' : 'End'}
				aria-valuemin={start}
				aria-valuemax={end}
				aria-valuenow={now[what]}
				aria-valuetext={when(now[what])}
				style:left="{x(now[what])}px"
				onpointerdown={take(what)}
				onpointermove={move}
				onpointerup={drop}
				onpointercancel={drop}
				onkeydown={key(what)}
			></div>
		{/each}
	</div>
</div>

<style>
	.slider {
		padding: 0 5px;
	}
	.in {
		position: relative;
		height: 56px;
	}
	svg {
		position: absolute;
		inset: 0;
		display: block;
		overflow: visible;
	}
	path.in {
		fill: var(--flow-in);
		opacity: 0.75;
	}
	path.out {
		fill: var(--flow-out);
		opacity: 0.75;
	}
	.zero {
		stroke: var(--page);
	}
	.ok {
		fill: var(--ink-good);
		opacity: 0.45;
	}
	.some {
		fill: var(--status-warning);
	}
	.none {
		fill: var(--edge-error);
	}
	.unknown {
		fill: var(--edge-control);
	}
	text {
		fill: var(--ink-muted);
		font-size: 11.5px;
		font-variant-numeric: tabular-nums;
	}
	.day {
		font-weight: 600;
		fill: var(--ink-secondary);
	}
	.shade {
		fill: var(--page);
		opacity: 0.72;
	}
	.window {
		position: absolute;
		top: 0;
		height: 35px;
		border: 1px solid var(--edge-control);
		border-radius: 3px;
		cursor: grab;
		touch-action: pan-y;
	}
	.grip {
		position: absolute;
		top: 5px;
		width: 9px;
		height: 25px;
		margin-left: -4.5px;
		border-radius: 3px;
		background: var(--surface);
		border: 1px solid var(--edge-control);
		cursor: ew-resize;
		touch-action: none;
	}
	.grip:focus-visible {
		outline: 2px solid var(--focus-ring);
	}
	.grip::before {
		content: '';
		position: absolute;
		inset: 6px 3px;
		border-left: 1px solid var(--ink-muted);
	}
	.grip::after {
		content: '';
		position: absolute;
		inset: -8px -14px;
	}
</style>
