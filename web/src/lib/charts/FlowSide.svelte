<script lang="ts">
	/** One direction of the time chart: its grid, gaps, bands and names. */
	import { axis } from '../format.ts';
	import { cutWords, gapSpot, headSpot, namesOf } from './labels.ts';
	import { isOff } from './pick.ts';
	import { fill, ink, isCut, type Band, type Series } from './series.ts';
	import { area, lines, stretches, yOf, type Box, type Side } from './stack.ts';

	interface Props {
		series: Series;
		side: Side;
		/** The same when the bands are at rest, and whether they still move. */
		rest?: Side;
		moves?: boolean;
		bands: readonly Band[];
		x: (i: number) => number;
		x0: number;
		x1: number;
		size: number;
		picked: readonly string[];
		/** The ID that the patterns of the chart begin with. */
		id: string;
		gap: string;
		most: number;
		slide: number;
		/** Where the words of the peak stand: all others go elsewhere. */
		keep: Box | null;
		/** It says the unit and the 0. */
		first: boolean;
	}
	let {
		series,
		side,
		rest = side,
		moves = false,
		bands,
		x,
		x0,
		x1,
		size,
		picked,
		id,
		gap,
		most,
		slide,
		keep,
		first
	}: Props = $props();

	/** Below this share of the routers a part of the picture is missing, and the chart says so. So it does for a cut point. */
	const ENOUGH = 0.95;
	const HEADS = { in: '↑ Inbound', out: '↓ Outbound', sum: 'In and out' };
	const n = $derived(series.n);
	const unit = $derived(axis(side.most, series.measure));
	const half = $derived((x1 - x0) / Math.max(1, n - 1) / 2);
	const wide = $derived((a: number, b: number) => {
		const left = Math.max(x0, x(a) - half * 2);
		return { x: left, width: Math.max(2, Math.min(x1, x(b) + half * 2) - left) };
	});
	const thin = $derived(
		stretches(n, (i) => {
			const c = series.covered[i];
			return (c != null && c < ENOUGH && c > 0) || isCut(series, i);
		})
	);
	const frame = $derived({ x, x0, x1, size });
	const head = $derived(headSpot(side, HEADS[side.dir], frame, keep));
	const taken = $derived(keep ? [keep, head.box] : [head.box]);
	const spot = $derived((text: string) => gapSpot(side, text, frame, keep ? [keep] : [], head.box));
	/** The full words, or the short ones where those have no room. */
	const said = $derived(gap && !spot(gap) ? 'No data' : gap);
	const missing = $derived(spot(said));
	const cut = $derived(first ? cutWords(series, (x1 - x0) / size) : '');
	const names = $derived(
		namesOf(series.bands, rest, { ...frame, n, most }, missing ? [...taken, missing.box] : taken)
	);
</script>

<g>
	{#each [0, ...lines(side)] as v (v)}
		{#if v > 0}<line class="grid" {x1} x2={x0} y1={yOf(side, v)} y2={yOf(side, v)} />{/if}
		{#if v > 0 || first}
			<text class="tick" x={x0 - 7 * size} y={yOf(side, v)} dy=".35em" text-anchor="end">
				{+(v / unit.per).toFixed(2)}
			</text>
		{/if}
	{/each}
	{#if first || side.up}
		<text class="tick" x={x0 - 7 * size} y={side.top - 15 * size} text-anchor="end">
			{unit.unit}
		</text>
	{/if}
	{#if cut}
		<text class="tick" x={x1} y={side.top - 15 * size} text-anchor="end">{cut}</text>
	{/if}
	{#each side.gaps as [a, b] (a)}
		<rect
			{...wide(a, b)}
			y={side.top}
			height={side.bottom - side.top}
			fill="url(#{id}-none)"
			data-gap={side.dir}
		/>
	{/each}
	{#each thin as [a, b] (a)}
		<rect
			class="part"
			{...wide(a, b)}
			y={side.top}
			height={side.bottom - side.top}
			fill="url(#{id}-none)"
		/>
	{/each}
	<g clip-path="url(#{id}-clip)">
		<g transform={slide ? `translate(${slide.toFixed(2)})` : undefined}>
			<!-- The outer band first: the line around a band covers the next one, and never its own tip. -->
			{#each [...bands.entries()].reverse() as [k, b] (b.key)}
				<path
					class={['band', { off: isOff(picked, b.key) }]}
					style:fill={fill(b.slot, side.dir)}
					data-key={b.key}
					d={area(side.edges[k] ?? { lo: [], hi: [] }, side.runs, x, (v) => yOf(side, v))}
				/>
			{/each}
		</g>
	</g>
	<line class="zero" x1={x0} x2={x1} y1={side.zero} y2={side.zero} />
	{#each names as p (p.key)}
		<text
			class={['name', { off: isOff(picked, p.key), moves }]}
			x={p.x}
			y={p.y}
			dy=".35em"
			text-anchor="middle"
			style:fill={ink(p.slot)}
			style:font-size="{p.px}px"
		>
			{p.word}
		</text>
	{/each}
	<text class="side" x={head.x} y={head.y} text-anchor={head.anchor}>{HEADS[side.dir]}</text>
	{#if missing}
		<text class="side" x={missing.x} y={missing.y} text-anchor={missing.anchor}>{said}</text>
	{/if}
</g>

<style>
	.grid {
		stroke: var(--chart-grid);
	}
	.zero {
		stroke: var(--ink);
		stroke-width: calc(1px * var(--s));
	}
	.band {
		stroke: var(--surface);
		stroke-width: var(--edge-line);
		stroke-linejoin: round;
		paint-order: stroke;
	}
	:global(svg.can) .band {
		cursor: pointer;
	}
	.band,
	.name {
		transition: opacity 160ms var(--ease);
	}
	.band.off {
		opacity: 0.16;
	}
	.name {
		font-weight: 650;
		letter-spacing: -0.01em;
		pointer-events: none;
	}
	.name.off {
		opacity: 0;
	}
	.name.moves {
		opacity: 0;
		transition: none;
	}
	.part {
		opacity: 0.34;
	}
</style>
