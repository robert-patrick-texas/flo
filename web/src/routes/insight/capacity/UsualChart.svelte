<script lang="ts">
	/** A line for now, on the band from the lowest to the highest of the weeks before. A gap stays open. */
	import { stretches } from '#lib/charts/stack.ts';
	import type { Values } from '#lib/charts/series.ts';
	import TimeFrame from '#lib/explore/TimeFrame.svelte';
	import { axis, step, type Measure } from '#lib/format.ts';
	import { when } from '#lib/time.ts';
	import { hourWords, hoursOf, type Usual } from './usual.ts';

	interface Props {
		usual: Usual;
		measure: Measure;
		dir: 'in' | 'out';
		at?: number | null;
		height?: number;
	}
	let { usual, measure, dir, at = $bindable(null), height = 220 }: Props = $props();
	const id = $props.id();
	const TOP = 20;
	const FOOT = 24;
	const series = $derived(hoursOf(usual, measure));
	const most = $derived(1.05 * Math.max(1, ...[...usual.value, ...usual.high].map((v) => v ?? 0)));
	const y = $derived((v: number): number => TOP + (1 - v / most) * (height - TOP - FOOT));
	const unit = $derived(axis(most, measure));
	const grid = $derived.by(() => {
		const by = step(most, 4);
		return Array.from({ length: Math.floor(most / by) + 1 }, (_, i) => i * by);
	});
	type X = (i: number) => number;
	const points = (list: Values, a: number, b: number, x: X): string[] =>
		Array.from(
			{ length: b - a + 1 },
			(_, i) => `${x(a + i).toFixed(1)},${y(list[a + i] ?? 0).toFixed(1)}`
		);
	/** One hour alone still gets a line that can be seen. */
	const lines = (list: Values, x: X): string =>
		stretches(list.length, (i) => list[i] != null)
			.map(([a, b]) => 'M' + points(list, a, b, x).join('L') + (a === b ? 'h2' : ''))
			.join('');
	const band = (x: X): string =>
		stretches(usual.low.length, (i) => usual.low[i] != null && usual.high[i] != null)
			.map(
				([a, b]) =>
					`M${points(usual.high, a, b, x).join('L')}L${points(usual.low, a, b, x).reverse().join('L')}Z`
			)
			.join('');
	const saying = $derived(
		at === null
			? 'Arrows move in time'
			: `${when(series.time(at))}: ${hourWords(usual, at, measure)}`
	);
</script>

<TimeFrame
	{series}
	label="Traffic {dir}bound beside its usual value"
	{saying}
	{height}
	bind:at
	{id}
>
	{#snippet children({ x, x0, x1 })}
		{#each grid as v (v)}
			<path class="grid" d="M{x0},{y(v)}H{x1}" />
			<text class="tick" x={x0 - 7} y={y(v)} dy=".35em" text-anchor="end">
				{+(v / unit.per).toFixed(2)}
			</text>
		{/each}
		<text class="tick" x={x0 - 7} y={TOP - 9} text-anchor="end">{unit.unit}</text>
		<path class="band" d={band(x)} />
		<path class="usual" d={lines(usual.usual, x)} />
		<path class="now" d={lines(usual.value, x)} />
		{#if at !== null}
			<line class="cursor" x1={x(at)} x2={x(at)} y1={TOP} y2={height - FOOT} />
			{#if usual.value[at] != null}<circle cx={x(at)} cy={y(usual.value[at] ?? 0)} r="3.5" />{/if}
		{/if}
	{/snippet}
</TimeFrame>
<p class="key" aria-hidden="true">
	<span><i class="now-key"></i>now</span>
	<span><i class="usual-key"></i>usual</span>
	<span><i class="band-key"></i>lowest to highest of the weeks before</span>
</p>

<style>
	path {
		fill: none;
	}
	.grid {
		stroke: var(--chart-grid);
	}
	.band {
		fill: color-mix(in srgb, var(--ink) 11%, transparent);
	}
	.usual {
		stroke: var(--ink-muted);
		stroke-width: 1.25px;
		stroke-dasharray: 4 3;
	}
	.now {
		stroke: var(--flow-in);
		stroke-width: 2.25px;
		stroke-linejoin: round;
	}
	circle {
		fill: var(--surface);
		stroke: var(--ink);
		stroke-width: 1.5px;
	}
	.key {
		display: flex;
		flex-wrap: wrap;
		gap: 2px 16px;
		margin: 4px 0 0;
		color: var(--ink-secondary);
		font-size: 12px;
		line-height: 17px;
	}
	.key span {
		display: inline-flex;
		align-items: center;
		gap: 6px;
	}
	i {
		display: inline-block;
		width: 16px;
		height: 0;
		border-top: 2.25px solid var(--flow-in);
	}
	.usual-key {
		border-top: 1.25px dashed var(--ink-muted);
	}
	.band-key {
		height: 9px;
		border: 0;
		background: color-mix(in srgb, var(--ink) 11%, transparent);
	}
</style>
