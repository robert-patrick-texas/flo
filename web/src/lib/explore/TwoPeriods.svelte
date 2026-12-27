<script lang="ts">
	/**
	 * Two periods on one time axis: this one as an area, the other one as a line over it. Both begin at the left edge, so the
	 * same hour of two days stands at the same place.
	 */
	import { cutWords } from '../charts/labels.ts';
	import { fill, PLAIN, type Series } from '../charts/series.ts';
	import { modeOf, stretches, valuesOf, type Mode } from '../charts/stack.ts';
	import { axis, step, words } from '../format.ts';
	import { when } from '../time.ts';
	import TimeFrame from './TimeFrame.svelte';

	interface Props {
		now: Series;
		/** With points of the same length. null: it is not here, and the page around says why. */
		before: Series | null;
		mode?: Mode;
		height?: number;
	}
	let { now, before, mode = 'both', height = 280 }: Props = $props();
	const id = $props.id();
	const TOP = 22;
	const HEADS = { in: '↑ Inbound', out: '↓ Outbound', sum: 'In and out' };
	let at = $state<number | null>(null);
	const n = $derived(now.n);
	const bottom = $derived(height - 24);
	const most = (values: readonly (number | null)[]): number =>
		values.reduce<number>((a, v) => Math.max(a, v ?? 0), 0);

	/** One scale for all of it: both periods, and both directions. */
	const sides = $derived.by(() => {
		const drawn = modeOf(now, mode);
		const dirs = drawn === 'both' ? (['in', 'out'] as const) : [drawn === 'total' ? 'sum' : drawn];
		const all = dirs.map((dir) => {
			const own = valuesOf(now.total, dir as 'in');
			const was = before ? valuesOf(before.total, dir as 'in').slice(0, n) : [];
			return { dir: dir as keyof typeof HEADS, own, was, max: Math.max(most(own), most(was)) };
		});
		const sum = all.reduce((a, s) => a + s.max, 0) || 1;
		const rooms = all.map((s) => Math.max(s.max * 1.06, sum * 0.12));
		const per = (bottom - TOP) / rooms.reduce((a, r) => a + r, 0);
		const zero = all.length > 1 ? TOP + (rooms[0] ?? 0) * per : bottom;
		const tick = step(sum, 6);
		return all.map((s, k) => {
			const sign = k === 0 ? -1 : 1;
			const y = (v: number): number => zero + sign * v * per;
			const lines = Math.floor((rooms[k] ?? 0) / tick);
			return { ...s, y, zero, lines: Array.from({ length: lines }, (_, i) => (i + 1) * tick) };
		});
	});
	const unit = $derived(axis(Math.max(...sides.map((s) => s.max)), now.measure));
	const path = (
		values: readonly (number | null)[],
		x: (i: number) => number,
		y: (v: number) => number,
		closed: boolean
	) =>
		stretches(values.length, (i) => values[i] != null)
			.map(([a, b]) => {
				const line = Array.from(
					{ length: b - a + 1 },
					(_, k) => `${x(a + k).toFixed(1)},${y(values[a + k] ?? 0).toFixed(1)}`
				).join('L');
				const base = y(0).toFixed(1);
				return closed
					? `M${x(a).toFixed(1)},${base}L${line}L${x(b).toFixed(1)},${base}Z`
					: `M${line}`;
			})
			.join('');
	const gaps = $derived((values: readonly (number | null)[]) =>
		stretches(n, (i) => values[i] == null)
	);
	const saying = $derived.by(() => {
		if (at === null)
			return 'Point at the chart, or use the arrows, to read both periods at one place.';
		const i = at;
		const both = sides.map((s) => {
			const way = s.dir === 'sum' ? '' : ` ${s.dir}`;
			const was = before ? ` against ${words(s.was[i], now.measure)}` : '';
			return `${words(s.own[i], now.measure)}${way}${was}`;
		});
		const other = before ? ` and ${when(before.time(i))}` : '';
		return `${when(now.time(i))}${other}: ${both.join('; ')}`;
	});
</script>

<p class="key">
	<span><i style:background={fill(PLAIN)}></i>This period</span>
	{#if before}<span><i class="line"></i>The other one</span>{/if}
	{#if cutWords(now)}<span>{cutWords(now)}</span>{/if}
	<span class="said">{saying}</span>
</p>
<TimeFrame series={now} label="Both periods" {saying} {height} bind:at {id}>
	{#snippet children({ x, x0, x1 })}
		<text class="tick" x={x0 - 7} y={TOP - 10} text-anchor="end">{unit.unit}</text>
		{#each sides as s, k (s.dir)}
			{#each s.lines as v (v)}
				<line class="grid" x1={x0} x2={x1} y1={s.y(v)} y2={s.y(v)} />
				<text class="tick" x={x0 - 7} y={s.y(v)} dy=".35em" text-anchor="end">
					{+(v / unit.per).toFixed(2)}
				</text>
			{/each}
			{#each gaps(s.own) as [a, b] (a)}
				<rect
					x={x(a)}
					width={Math.max(2, x(b) - x(a))}
					y={Math.min(s.zero, s.y(s.max))}
					height={Math.max(1, Math.abs(s.y(s.max) - s.zero))}
					fill="url(#{id}-none)"
					data-gap={s.dir}
				/>
			{/each}
			<path style:fill={fill(PLAIN, s.dir)} d={path(s.own, x, s.y, true)} />
			<path class="was" d={path(s.was, x, s.y, false)} />
			<text class="side" x={x0 + 8} y={k === 0 ? TOP - 4 : bottom - 4}>{HEADS[s.dir]}</text>
		{/each}
		<line class="zero" x1={x0} x2={x1} y1={sides[0]?.zero} y2={sides[0]?.zero} />
		{#if at !== null}
			<line class="cursor" x1={x(at)} x2={x(at)} y1={TOP} y2={bottom} />
		{/if}
	{/snippet}
</TimeFrame>

<style>
	.key {
		display: flex;
		flex-wrap: wrap;
		gap: 2px 18px;
		margin: 0 0 8px;
		color: var(--ink-secondary);
		font-size: 12.5px;
		font-variant-numeric: tabular-nums;
	}
	i {
		display: inline-block;
		width: 16px;
		height: 9px;
		margin-right: 6px;
		border-radius: 2px;
	}
	i.line {
		height: 0;
		border-top: 2px solid var(--ink);
		vertical-align: middle;
	}
	.said {
		color: var(--ink-muted);
	}
	.grid {
		stroke: var(--chart-grid);
	}
	.zero {
		stroke: var(--ink);
	}
	.was {
		fill: none;
		stroke: var(--ink);
		stroke-width: 1.6px;
		stroke-linejoin: round;
	}
</style>
