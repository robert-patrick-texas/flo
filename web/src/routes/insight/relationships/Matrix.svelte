<script lang="ts">
	/**
	 * A matrix of up to 101 by 101 cells. It is one picture with a path for each color, because ten thousand elements would make
	 * the page slow. The pointer or the arrow keys read a cell, and Enter or a click chooses it. The table of the panel has the
	 * same numbers.
	 */
	import { words, type Measure } from '#lib/format.ts';
	import { idOf, REST, type Grid } from '#lib/charts/series.ts';
	import Figures from './Figures.svelte';
	import { isLit, stepsOf } from './matrix.ts';
	import HeatKey from '#lib/charts/HeatKey.svelte';
	import { UNSEEN } from '#lib/charts/known.ts';
	import Name from './Name.svelte';

	interface Props {
		caption: string;
		grid: Grid;
		measure: Measure;
		byRow?: boolean;
		/** Chosen at each end. */
		near?: readonly string[];
		far?: readonly string[];
		/** What the rows and columns are. */
		field: string;
		onpick?: (row: string, col: string) => void;
	}
	let {
		caption,
		grid,
		measure,
		byRow = false,
		near = [],
		far = [],
		field,
		onpick
	}: Props = $props();
	const id = $props.id();
	const GAP = 1;
	const MOVES: Record<string, readonly [number, number]> = {
		ArrowUp: [-1, 0],
		ArrowDown: [1, 0],
		ArrowLeft: [0, -1],
		ArrowRight: [0, 1]
	};
	const HIGHEST = 760;
	/** From this width on a cell has room for its figure. */
	const FIGURE = 44;
	const WIDEST = 96;
	const TALL = 38;
	let wide = $state(900);
	let at = $state<{ r: number; c: number } | null>(null);
	const { rows, cols, value } = $derived(grid);
	const names = $derived([...rows, ...cols].map((k) => k.name.length));
	const edge = $derived(Math.min(150, 14 + Math.max(...names) * 6.2));
	/** Few enough for a figure in each cell. */
	const room = $derived(Math.floor((wide - edge - 2) / Math.max(1, cols.length)));
	const figures = $derived(room >= FIGURE && rows.length * TALL <= HIGHEST);
	/** As large as the panel allows, and no higher than a screen where that leaves room for the names. */
	const size = $derived(
		figures
			? Math.min(WIDEST, room)
			: Math.max(
					10,
					Math.min(30, room, Math.max(13, Math.floor(HIGHEST / Math.max(1, rows.length))))
				)
	);
	const tall = $derived(figures ? TALL : size);
	const width = $derived(edge + cols.length * size);
	const height = $derived(edge + rows.length * tall);
	const heat = $derived(stepsOf(grid, byRow));
	const lit = $derived(isLit(near, far));
	const off = $derived((r: number, c: number) => !lit(rows[r]?.id ?? '', cols[c]?.id ?? ''));
	const box = $derived(
		(r: number, c: number) =>
			`M${edge + c * size},${edge + r * tall}h${size - GAP}v${tall - GAP}h${GAP - size}z`
	);
	/** One path for each look: a step of the ramp, no data, and nothing. A cell in which none was seen stays empty. */
	const paths = $derived.by(() => {
		const out: Record<string, string> = {};
		value.forEach((row, r) =>
			row.forEach((v, c) => {
				if (v === undefined) return;
				const look = v === null ? 'void' : v === 0 ? 'zero' : `${heat.step(r, c)}`;
				const key = off(r, c) && look !== 'zero' ? `${look} off` : look;
				out[key] = (out[key] ?? '') + box(r, c);
			})
		);
		return Object.entries(out).map(([key, d]) => {
			const [look = '', dim] = key.split(' ');
			return { key, d, look, dim: dim !== undefined };
		});
	});
	const ranks = $derived(
		value.flatMap((row, r) =>
			row.flatMap((_, c) => {
				const n = heat.heat.rank(r, c);
				return n > 0 && !off(r, c) ? [{ n, r, c }] : [];
			})
		)
	);
	const some = $derived((v: number | null | undefined) => value.some((row) => row.includes(v)));
	const said = (v: number | null | undefined): string =>
		v === undefined ? UNSEEN : words(v, measure);
	const read = $derived.by(() => {
		const [from, to] = [at && rows[at.r], at && cols[at.c]];
		if (!at || !from || !to) return null;
		const [r, c] = [rows, cols].map((keys, i) =>
			keys.findIndex((k) => idOf(k) === idOf(i === 0 ? to : from))
		) as [number, number];
		/** The way back is another cell, and a cut can leave it out. */
		const has = idOf(from) !== idOf(to) && r >= 0 && c >= 0;
		return { from, to, value: value[at.r]?.[at.c], back: has ? said(value[r]?.[c]) : '' };
	});
	function move(e: PointerEvent): void {
		const from = (e.currentTarget as Element).getBoundingClientRect();
		const c = Math.floor((e.clientX - from.left - edge) / size);
		const r = Math.floor((e.clientY - from.top - edge) / tall);
		at = r >= 0 && c >= 0 && r < rows.length && c < cols.length ? { r, c } : null;
	}
	/** What a cut left over is no value to narrow to. */
	function pick(): void {
		if (read && idOf(read.from) !== REST && idOf(read.to) !== REST)
			onpick?.(read.from.id, read.to.id);
	}
	function key(e: KeyboardEvent): void {
		const by = MOVES[e.key];
		if (by) {
			const clamp = (v: number, n: number): number => Math.max(0, Math.min(n - 1, v));
			const now = at ?? { r: 0, c: 0 };
			at = at
				? { r: clamp(now.r + by[0], rows.length), c: clamp(now.c + by[1], cols.length) }
				: now;
		} else if (e.key === 'Enter' || e.key === ' ') pick();
		else if (e.key === 'Escape') at = null;
		else return;
		e.preventDefault();
	}
	const shown = $derived((axis: 'r' | 'c', i: number) => at?.[axis] === i);
	const font = $derived(Math.min(12, size - 1.5));
</script>

<p class="read" role="status">
	{#if read}
		<b><Name of={read.from} {field} /></b> to <b><Name of={read.to} {field} /></b>&ensp;{said(
			read.value
		)}
		{#if read.back}<span>&ensp;back {read.back}</span>{/if}
	{:else}<span>A row sends, and a column receives. Point at a cell to read it.</span>{/if}
</p>
<div class="scroll" bind:clientWidth={wide}>
	<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
	<svg
		{width}
		{height}
		role="application"
		tabindex="0"
		aria-label="{caption}. The arrow keys read a cell{onpick ? ', and Enter chooses it' : ''}."
		onpointermove={move}
		onpointerdown={move}
		onpointerleave={(e) => {
			if (e.pointerType === 'mouse') at = null;
		}}
		onclick={pick}
		onkeydown={key}
	>
		<defs>
			<pattern
				id="{id}-none"
				width="5"
				height="5"
				patternUnits="userSpaceOnUse"
				patternTransform="rotate(-45)"
			>
				<rect width="1.4" height="5" />
			</pattern>
		</defs>
		{#if at}
			<rect class="cross" x="0" y={edge + at.r * tall - GAP / 2} {width} height={tall} />
			<rect class="cross" x={edge + at.c * size - GAP / 2} y="0" width={size} {height} />
		{/if}
		{#each paths as p (p.key)}
			<path
				d={p.d}
				data-look={p.look}
				class={{ zero: p.look === 'zero', dim: p.dim }}
				fill={p.look === 'void' ? `url(#${id}-none)` : undefined}
				style:fill={/\d/.test(p.look) ? `var(--heat-${p.look})` : undefined}
			/>
		{/each}
		{#each rows as k, r (idOf(k))}
			<text
				class={{ on: shown('r', r) || near.includes(k.id) || far.includes(k.id) }}
				x={edge - 6}
				y={edge + (r + 0.5) * tall}
				dy=".34em"
				text-anchor="end"
				font-size={font}
			>
				{k.name}
			</text>
		{/each}
		{#each cols as k, c (idOf(k))}
			<text
				class={{ on: shown('c', c) || near.includes(k.id) || far.includes(k.id) }}
				transform="translate({edge + c * size + size / 2},{edge - 6}) rotate(-90)"
				dy=".34em"
				font-size={font}
			>
				{k.name}
			</text>
		{/each}
		{#if figures}<Figures {value} {measure} {edge} {size} {tall} {off} step={heat.step} />{/if}
		{#each ranks as { n, r, c } (n)}
			{const x = $derived(figures ? 12 : size / 2)}
			<g transform="translate({edge + c * size + x - GAP / 2},{edge + (r + 0.5) * tall - GAP / 2})">
				<circle r={Math.min(8, size / 2 - 0.5)} />
				<text class="rank" dy=".35em" text-anchor="middle" font-size={Math.min(10.5, size - 3)}>
					{n}
				</text>
			</g>
		{/each}
		{#if at}
			<rect
				class="at"
				x={edge + at.c * size - 1}
				y={edge + at.r * tall - 1}
				width={size + 1}
				height={tall + 1}
			/>
		{/if}
	</svg>
</div>
<HeatKey
	heat={byRow ? undefined : heat.heat}
	{measure}
	hatch={some(null)}
	empty={some(undefined)}
	plain={some(0)}
/>

<style>
	.read {
		min-height: 22px;
		margin: 0 0 4px;
		font-size: 14px;
		font-variant-numeric: tabular-nums;
	}
	.read span {
		color: var(--ink-secondary);
	}
	.read :global(a) {
		color: inherit;
	}
	.scroll {
		overflow-x: auto;
	}
	svg {
		display: block;
		touch-action: pan-x pan-y;
		cursor: pointer;
	}
	svg:focus-visible {
		outline: 2px solid var(--focus-ring);
		outline-offset: -1px;
	}
	pattern rect {
		fill: var(--hatch);
	}
	text {
		fill: var(--ink-secondary);
		pointer-events: none;
	}
	text.on {
		fill: var(--ink);
		font-weight: 700;
	}
	.cross {
		fill: var(--tint);
	}
	.zero {
		fill: var(--surface-alt);
	}
	.dim {
		opacity: 0.22;
	}
	circle {
		fill: var(--ink);
	}
	.rank {
		fill: var(--surface);
		font-weight: 700;
	}
	.at {
		fill: none;
		stroke: var(--ink);
		stroke-width: 2px;
	}
</style>
