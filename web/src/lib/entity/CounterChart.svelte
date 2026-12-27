<script lang="ts">
	/** What an interface counted one way, as an area, and what the flows hold, as a line on it. They should lie on each other. */
	import type { Schema } from '../api/client.ts';
	import Lines from '../charts/Lines.svelte';
	import { gridOf } from '../charts/lines.ts';
	import Reading from '../charts/Reading.svelte';
	import TimeFrame from '../explore/TimeFrame.svelte';
	import { axis, words } from '../format.ts';
	import { when } from '../time.ts';
	import { timesOf } from './five.ts';

	interface Props {
		page: Schema['InterfacePage'];
		way: 'in' | 'out';
		height?: number;
	}
	let { page, way, height = 140 }: Props = $props();
	const id = $props.id();
	const TOP = 6;
	const FOOT = 24;
	let at = $state<number | null>(null);

	const series = $derived(timesOf(page));
	const label = $derived(way === 'in' ? '↑ In' : '↓ Out');
	const flows = $derived({ name: 'by flows', values: page[`flow_${way}`], thin: true });
	const lines = $derived(
		page[`counter_${way}`].length > 0
			? [{ name: 'counted', values: page[`counter_${way}`], thin: false }, flows]
			: [{ ...flows, thin: false }]
	);
	const most = $derived(Math.max(1, ...lines.flatMap((l) => l.values.map((v) => v ?? 0))));
	const unit = $derived(axis(most, 'bits_per_second'));
	const y = $derived((v: number) => TOP + (1 - v / most) * (height - TOP - FOOT));
	/** The newest step that is known, while nobody points at one. */
	const shown = $derived(at ?? lines[0]?.values.findLastIndex((v) => v != null) ?? -1);
	const said = $derived(
		shown < 0
			? 'no data'
			: lines
					.map((l) => (lines.length > 1 ? `${l.name} ` : '') + words(l.values[shown] ?? null))
					.join(', ')
	);
	const time = $derived(shown < 0 ? '' : when(series.time(shown)));
</script>

<Reading {label} {said} {time}>
	<TimeFrame {series} {label} saying={time ? `${time}: ${said}` : said} {height} bind:at {id}>
		{#snippet children({ x, x0, x1 })}
			{#each gridOf(most, 3) as v (v)}
				<line class="grid" {x1} x2={x0} y1={y(v)} y2={y(v)} />
				<text class="tick" x={x0 - 6} y={y(v) + 4} text-anchor="end">
					{v / unit.per}
				</text>
			{/each}
			<text class="tick" x={x0 - 6} y={height - 5} text-anchor="end">{unit.unit}</text>
			<Lines {lines} {x} {y} />
			{#if at !== null}<line class="cursor" x1={x(at)} x2={x(at)} y1={TOP} y2={y(0)} />{/if}
		{/snippet}
	</TimeFrame>
</Reading>

<style>
	.grid {
		stroke: var(--chart-grid);
	}
</style>
