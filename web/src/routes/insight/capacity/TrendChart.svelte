<script lang="ts">
	/** The busy hour of each working day, the straight line through them, and the day on which it meets the rate. */
	import { step, words } from '#lib/format.ts';
	import { nearly, outcome, picture } from './trend.ts';
	import { dateWords, type Dir, type Forecast } from './use.ts';

	let { forecast, dir }: { forecast: Forecast; dir: Dir } = $props();
	const HEIGHT = 230;
	const TOP = 18;
	const FOOT = 22;
	/** Room for "50.0 Mbps". */
	const X0 = 64;
	let width = $state(360);
	const p = $derived(picture(forecast, dir));
	const rate = $derived(forecast.use[dir].rate);
	const x = $derived((at: number): number =>
		p ? X0 + ((at - p.from) / (p.to - p.from)) * (width - X0 - 6) : 0
	);
	const y = $derived((v: number): number =>
		p ? TOP + (1 - v / p.most) * (HEIGHT - TOP - FOOT) : 0
	);
	const grid = $derived.by(() => {
		if (!p) return [];
		const by = step(p.most, 4);
		return Array.from({ length: Math.floor(p.most / by) }, (_, i) => (i + 1) * by);
	});
	const said = $derived(outcome(forecast, dir));
	const also = $derived(nearly(forecast, dir));
	/** What stands behind the date is about the way that fills first. */
	const why = $derived(dir === (forecast.use.fills ?? dir) ? forecast.use.assumptions : []);
	/** "Dec 21": the year stands in the words. */
	const short = (at: number): string =>
		dateWords(new Date(at).toISOString().slice(0, 10)).replace(/,.*/, '');
</script>

<p class="said"><b>{said}.</b> {also}</p>
{#if p && p.dots.length > 0}
	<div bind:clientWidth={width}>
		<svg
			viewBox="0 0 {width} {HEIGHT}"
			height={HEIGHT}
			role="img"
			aria-label="Busy hour of {p.dots.length} working days, {dir}bound. {said}. {also}"
		>
			{#each grid as v (v)}
				<path class="grid" d="M{X0},{y(v)}H{width}" />
				<text x={X0 - 6} y={y(v)} dy=".35em" text-anchor="end">{words(v)}</text>
			{/each}
			{#if rate > 0}
				<path class="nearly" d="M{X0},{y(rate * 0.8)}H{width}" />
				<text class="label" x={X0 + 4} y={y(rate * 0.8) - 4}>80%</text>
				<path class="rate" d="M{X0},{y(rate)}H{width}" />
				<text class="label" x={X0 + 4} y={y(rate) - 5}>{words(rate)}, the whole line</text>
			{/if}
			{#each p.dots as d (d.at)}<circle cx={x(d.at)} cy={y(d.value)} r="2.5" />{/each}
			{#if p.line}
				<path class="line" d="M{x(p.from)},{y(p.line.first)}L{x(p.today)},{y(p.line.last)}" />
				<path class="ahead" d="M{x(p.today)},{y(p.line.last)}L{x(p.to)},{y(p.line.end)}" />
			{/if}
			{#if p.full !== null && p.full > p.today}
				<circle class="full" cx={x(p.full)} cy={y(rate)} r="4.5" />
			{/if}
			<path class="today" d="M{x(p.today)},{TOP}V{HEIGHT - FOOT}" />
			<text x={X0} y={HEIGHT - 5}>{short(p.from)}</text>
			<text x={x(p.today)} y={HEIGHT - 5} text-anchor="middle">{short(p.today)}</text>
			{#if x(p.to) - x(p.today) > 70}
				<text x={width - 2} y={HEIGHT - 5} text-anchor="end">{short(p.to)}</text>
			{/if}
		</svg>
	</div>
{/if}
{#if why.length > 0}
	<ul>
		{#each why as line, i (i)}<li>{line}</li>{/each}
	</ul>
{/if}

<style>
	.said {
		margin: 0 0 6px;
		font-size: 13.5px;
		line-height: 19px;
	}
	.said b {
		font-weight: 650;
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
	.rate {
		stroke: var(--ink);
		stroke-width: 1.5px;
	}
	.nearly {
		stroke: var(--ink-warning);
		stroke-dasharray: 5 4;
	}
	.line,
	.ahead {
		stroke: var(--flow-in);
		stroke-width: 2px;
	}
	.ahead {
		stroke-dasharray: 3 4;
	}
	.today {
		stroke: var(--chart-axis);
		stroke-dasharray: 1 3;
	}
	circle {
		fill: var(--flow-in);
	}
	.full {
		fill: var(--surface);
		stroke: var(--status-critical);
		stroke-width: 2.5px;
	}
	text {
		fill: var(--ink-muted);
		font-size: 11.5px;
		font-variant-numeric: tabular-nums;
	}
	.label {
		fill: var(--ink-secondary);
		font-weight: 600;
		paint-order: stroke;
		stroke: var(--surface);
		stroke-width: 4px;
		stroke-linejoin: round;
	}
	ul {
		margin: 8px 0 0;
		padding-left: 16px;
		color: var(--ink-muted);
		font-size: 12.5px;
		line-height: 17px;
	}
</style>
