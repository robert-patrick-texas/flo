<script lang="ts">
	/**
	 * One line against its rate, each way by itself: the full height is the rate, so the picture shows how full it was. In
	 * and out are two charts on one time axis, because each way has the whole rate.
	 */
	import FlowSide from '../charts/FlowSide.svelte';
	import { NEARLY } from '../charts/circuit.ts';
	import { textWidth } from '../charts/labels.ts';
	import type { Series } from '../charts/series.ts';
	import { sides, yOf, type Side } from '../charts/stack.ts';
	import { percent, step, words } from '../format.ts';
	import { when } from '../time.ts';
	import TimeFrame from './TimeFrame.svelte';

	interface Props {
		series: Series;
		label: string;
		rate: { in: number; out: number };
		/** The point under the pointer or the arrows. */
		at?: number | null;
		gap?: string;
		height?: number;
		picked?: readonly string[];
	}
	let {
		series,
		label,
		rate,
		at = $bindable(null),
		gap = '',
		height = 440,
		picked = []
	}: Props = $props();
	const id = $props.id();
	const TOP = 26;
	const BETWEEN = 34;
	/** Above the rate: its words, and which way this is, with what is missing. */
	const HEAD = 34;
	const each = $derived((height - TOP - 22 - BETWEEN) / 2);

	/** The scale is the rate, and more only where the traffic was above it. */
	const scaled = $derived(
		(['in', 'out'] as const)
			.filter((d) => series.dirs.includes(d))
			.flatMap((dir, k): (Side & { rate: number })[] => {
				const top = TOP + k * (each + BETWEEN);
				const one = sides(series.bands, series.n, dir, false, top, top + each, 4)[0];
				if (!one) return [];
				const most = Math.max(rate[dir], one.max);
				const per = (each - HEAD) / most;
				const zero = top + each;
				return [{ ...one, up: true, zero, per, most, tick: step(most, 4), rate: rate[dir] }];
			})
	);
	const share = (dir: 'in' | 'out', i: number): string => {
		const v = series.total[dir][i];
		return v == null ? 'no data' : `${percent(v / rate[dir])}, ${words(v, series.measure)}`;
	};
	const ofLine = (side: { rate: number }): string => `${words(side.rate)}, the whole line`;
	const saying = $derived.by(() => {
		if (at === null) return 'Arrows move in time';
		const i = at;
		return `${when(series.time(i))}: ${series.dirs.map((d) => `${d} ${share(d, i)}`).join('; ')}`;
	});
</script>

<TimeFrame {series} {label} {saying} {height} bind:at {id}>
	{#snippet children({ x, x0, x1 })}
		{#each scaled as side (side.dir)}
			<FlowSide
				{series}
				{side}
				bands={series.bands}
				{x}
				{x0}
				{x1}
				size={1}
				{picked}
				{id}
				{gap}
				most={18}
				slide={0}
				keep={{
					x0: x1 - textWidth(ofLine(side), 12),
					x1,
					y0: yOf(side, side.rate) - 17,
					y1: yOf(side, side.rate * NEARLY)
				}}
				first
			/>
			<line class="full" x1={x0} x2={x1} y1={yOf(side, side.rate)} y2={yOf(side, side.rate)} />
			<text class="side" x={x1} y={yOf(side, side.rate) - 5} text-anchor="end">
				{ofLine(side)}
			</text>
			<line
				class="nearly"
				x1={x0}
				x2={x1}
				y1={yOf(side, side.rate * NEARLY)}
				y2={yOf(side, side.rate * NEARLY)}
			/>
			<text class="tick" x={x1} y={yOf(side, side.rate * NEARLY) - 4} text-anchor="end">80%</text>
			{#if at !== null}
				<line class="cursor" x1={x(at)} x2={x(at)} y1={side.top} y2={side.bottom} />
			{/if}
		{/each}
	{/snippet}
</TimeFrame>

<style>
	.full {
		stroke: var(--ink);
		stroke-width: 1.5px;
	}
	.nearly {
		stroke: var(--ink-warning);
		stroke-dasharray: 5 4;
	}
</style>
