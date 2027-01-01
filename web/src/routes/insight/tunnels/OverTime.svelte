<script lang="ts">
	/** Lines over one time: the inside is dashed, because it is the same traffic and no tunnel. A gap stays open. */
	import { gridOf, linesOf } from '#lib/charts/lines.ts';
	import type { Series, Values } from '#lib/charts/series.ts';
	import TimeFrame from '#lib/explore/TimeFrame.svelte';
	import { axis, words } from '#lib/format.ts';
	import { when } from '#lib/time.ts';
	import { momentWords, type Line } from './tunnels.ts';

	let { lines, series }: { lines: readonly Line[]; series: Series } = $props();
	const id = $props.id();
	const [height, TOP, FOOT] = [240, 20, 24];
	let at = $state<number | null>(null);
	const most = $derived(1.05 * Math.max(1, ...lines.flatMap((l) => l.values.map((v) => v ?? 0))));
	const y = $derived((v: number): number => TOP + (1 - v / most) * (height - TOP - FOOT));
	const unit = $derived(axis(most, 'bits_per_second'));
	/** A step alone still gets a line that can be seen. */
	const path = (list: Values, x: (i: number) => number): string =>
		linesOf(list, x, y)
			.map((l) => l.line + (l.alone ? 'h2' : ''))
			.join('');
	const color = (l: Line): string => (l.slot === null ? 'var(--ink)' : `var(--app-${l.slot})`);
	const saying = $derived(
		at === null ? 'Arrows move in time' : `${when(series.time(at))}: ${momentWords(lines, at)}`
	);
</script>

<TimeFrame {series} label="Traffic of each tunnel over time" {saying} {height} bind:at {id}>
	{#snippet children({ x, x0, x1 })}
		{#each gridOf(most, 4) as v (v)}
			<path class="grid" d="M{x0},{y(v)}H{x1}" />
			<text class="tick" x={x0 - 7} y={y(v)} dy=".35em" text-anchor="end">
				{+(v / unit.per).toFixed(2)}
			</text>
		{/each}
		<text class="tick" x={x0 - 7} y={TOP - 9} text-anchor="end">{unit.unit}</text>
		{#each lines as l, i (i)}
			<path class={{ inside: l.slot === null }} d={path(l.values, x)} style:stroke={color(l)} />
		{/each}
		{#if at !== null}
			<line class="cursor" x1={x(at)} x2={x(at)} y1={TOP} y2={height - FOOT} />
		{/if}
	{/snippet}
</TimeFrame>
<ul>
	{#each lines as l, i (i)}
		{const v = $derived(at === null ? undefined : (l.values[at] ?? null))}
		<li>
			<i class={{ inside: l.slot === null }} style:border-color={color(l)}></i>
			{l.name}{#if v !== undefined}<b>{v === null ? 'not known' : words(v)}</b>{/if}
		</li>
	{/each}
</ul>

<style>
	path {
		fill: none;
		stroke-width: 2px;
		stroke-linejoin: round;
	}
	.grid {
		stroke: var(--chart-grid);
		stroke-width: 1px;
	}
	path.inside {
		stroke-width: 1.5px;
		stroke-dasharray: 5 4;
	}
	ul {
		display: flex;
		flex-wrap: wrap;
		gap: 4px 18px;
		min-height: 20px;
		margin: 6px 0 0;
		padding: 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
		list-style: none;
	}
	li {
		display: inline-flex;
		align-items: center;
		gap: 6px;
	}
	i {
		width: 16px;
		border-top: 2.5px solid;
	}
	i.inside {
		border-top: 1.5px dashed;
	}
	b {
		color: var(--ink);
		font-weight: 600;
		font-variant-numeric: tabular-nums;
	}
</style>
