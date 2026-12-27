<script lang="ts">
	/** What an interface counted one way, as an area, and what the flows hold, as a line on it. They should lie on each other. */
	import type { Schema } from '../api/client.ts';
	import type { Values } from '../charts/series.ts';
	import { stretches } from '../charts/stack.ts';
	import TimeFrame from '../explore/TimeFrame.svelte';
	import { axis, step, words } from '../format.ts';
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
		page.from_counters
			? [{ name: 'counted', values: page[`counter_${way}`], thin: false }, flows]
			: [{ ...flows, thin: false }]
	);
	const most = $derived(Math.max(1, ...lines.flatMap((l) => l.values.map((v) => v ?? 0))));
	const grid = $derived.by(() => {
		const by = step(most, 3);
		return Array.from({ length: Math.floor(most / by) + 1 }, (_, i) => i * by);
	});
	const unit = $derived(axis(most, 'bits_per_second'));
	const y = $derived((v: number) => TOP + (1 - v / most) * (height - TOP - FOOT));
	/** A gap stays open. */
	const parts = (values: Values, x: (i: number) => number) =>
		stretches(values.length, (i) => values[i] != null).map(([a, b]) => ({
			a,
			b,
			d: Array.from(
				{ length: b - a + 1 },
				(_, i) => `${x(a + i).toFixed(1)},${y(values[a + i] ?? 0).toFixed(1)}`
			).join('L')
		}));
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

<figure>
	<figcaption>
		<b>{label}</b>
		<span>{said}</span>
		<small>{time}</small>
	</figcaption>
	<TimeFrame {series} {label} saying={time ? `${time}: ${said}` : said} {height} bind:at {id}>
		{#snippet children({ x, x0, x1 })}
			{#each grid as v (v)}
				<line class="grid" {x1} x2={x0} y1={y(v)} y2={y(v)} />
				<text class="tick" x={x0 - 6} y={y(v) + 4} text-anchor="end">
					{v / unit.per}
				</text>
			{/each}
			<text class="tick" x={x0 - 6} y={height - 5} text-anchor="end">{unit.unit}</text>
			{#each lines as l (l.name)}
				{#each parts(l.values, x) as p (p.a)}
					{#if !l.thin}<path class="under" d="M{x(p.a)},{y(0)}L{p.d}L{x(p.b)},{y(0)}Z" />{/if}
					<path class={{ line: true, thin: l.thin }} d="M{p.d}" />
				{/each}
			{/each}
			{#if at !== null}<line class="cursor" x1={x(at)} x2={x(at)} y1={TOP} y2={y(0)} />{/if}
		{/snippet}
	</TimeFrame>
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
</style>
