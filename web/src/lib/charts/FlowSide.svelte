<script lang="ts">
	/** One direction of the time chart: its grid, gaps, bands and names. */
	import { axis } from '../format.ts';
	import { gapSpot, namesOf } from './labels.ts';
	import { fill, type Band, type Series } from './series.ts';
	import { area, lines, stretches, yOf, type Box, type Side } from './stack.ts';

	interface Props {
		series: Series;
		side: Side;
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
		/** Where the words of the peak stand: a name goes elsewhere. */
		keep: Box | null;
	}
	let { series, side, bands, x, x0, x1, size, picked, id, gap, most, slide, keep }: Props =
		$props();

	/** Below this share of the routers a part of the picture is missing, and the chart says so. */
	const ENOUGH = 0.95;
	const HEADS = { in: '↑ Inbound', out: '↓ Outbound', sum: 'In and out' };
	const n = $derived(series.n);
	const unit = $derived(axis(side.max, series.measure));
	const half = $derived((x1 - x0) / Math.max(1, n - 1) / 2);
	const wide = $derived((a: number, b: number) => {
		const left = Math.max(x0, x(a) - half * 2);
		return { x: left, width: Math.max(2, Math.min(x1, x(b) + half * 2) - left) };
	});
	const thin = $derived(
		stretches(n, (i) => {
			const c = series.covered[i];
			return c != null && c < ENOUGH && c > 0;
		})
	);
	const names = $derived(namesOf(bands, side, { x, x0, x1, n, size, most }, keep));
	const head = $derived(side.up ? side.top + 12 * size : side.bottom - 8 * size);
	const missing = $derived(gapSpot(side, gap, { x, x0, x1, size }, keep));
</script>

<g>
	{#each [0, ...lines(side)] as v (v)}
		{#if v > 0}<line class="grid" {x1} x2={x0} y1={yOf(side, v)} y2={yOf(side, v)} />{/if}
		{#if v > 0 || side.up}
			<text class="tick" x={x0 - 7 * size} y={yOf(side, v)} dy=".35em" text-anchor="end">
				{+(v / unit.per).toFixed(2)}
			</text>
		{/if}
	{/each}
	{#if side.up}
		<text class="tick" x={x0 - 7 * size} y={side.top - 15 * size} text-anchor="end">
			{unit.unit}
		</text>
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
			{#each bands as b, k (b.key)}
				<path
					class={['band', { off: picked.length > 0 && !picked.includes(b.key) }]}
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
			class={['name', { off: picked.length > 0 && !picked.includes(p.key) }]}
			x={p.x}
			y={p.y}
			dy=".35em"
			text-anchor="middle"
			style:fill="var(--app-{p.slot}-on)"
			style:font-size="{p.px}px"
		>
			{p.word}
		</text>
	{/each}
	<text class="side" x={x0 + 8} y={head}>{HEADS[side.dir]}</text>
	{#if missing}
		<text class="side" x={missing.x} y={missing.y} text-anchor={missing.anchor}>{gap}</text>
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
	.tick {
		fill: var(--ink-muted);
		font-size: calc(11.5px * var(--s));
		font-variant-numeric: tabular-nums;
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
	.band {
		stroke: var(--surface);
		stroke-width: var(--edge-line);
		stroke-linejoin: round;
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
	.part {
		opacity: 0.34;
	}
</style>
