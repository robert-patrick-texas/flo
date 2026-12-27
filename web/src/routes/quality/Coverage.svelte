<script lang="ts">
	/**
	 * One row for each site: above the line what came in, below it what went out, as in every time chart of flo. A full bar is
	 * complete, a low one is a part, a red line is silence, and a hatch is not known.
	 */
	import { percent } from '#lib/format.ts';
	import type { Schema } from '#lib/api/client.ts';
	import { gaps, shareOf, stretchesOf } from '#lib/admin/runs.ts';
	import { pageOf } from '#lib/entity/open.ts';
	import { period, ticks } from '#lib/time.ts';
	import { cellsOf, edgesOf } from './coverage.ts';

	interface Props {
		grid: Schema['CoverageGrid'];
		rows: readonly Schema['CoverageRow'][];
		/** The period of the page. The first and the last cell can reach over its ends. */
		info: Schema['Info'] | undefined;
	}
	let { grid, rows, info }: Props = $props();
	const LANES = ['in', 'out'] as const;
	const start = $derived(Date.parse(grid.start));
	const step = $derived(grid.step * 1000);
	const n = $derived(cellsOf(grid));
	const edge = $derived(edgesOf(grid, info));
	let width = $state(600);
	const marks = $derived(ticks(start, start + n * step, Math.max(2, Math.floor(width / 90))));
	const pct = $derived((cell: number) => `${(cell / n) * 100}%`);
	/** The cell under the pointer. */
	let over = $state<{ row: Schema['CoverageRow']; i: number } | null>(null);

	function move(e: PointerEvent, row: Schema['CoverageRow']): void {
		const box = (e.currentTarget as Element).getBoundingClientRect();
		const i = Math.floor(((e.clientX - box.left) / box.width) * n);
		over = { row, i: Math.min(n - 1, Math.max(0, i)) };
	}
	const cell = (v: number | null | undefined): string =>
		v == null ? 'not known' : v <= 0 ? 'silent' : percent(v);
	const share = (v: number | null): string => (v === null ? 'not known' : percent(v));
	const said = $derived.by(() => {
		if (!over) return 'Point at a cell to read it. The table has each gap with its times.';
		const { row, i } = over;
		const when = period(edge(i), edge(i + 1));
		return `${row.site.name}, ${when}: in ${cell(row.in[i])}, out ${cell(row.out[i])}`;
	});
</script>

<p class="said">{said}</p>
<div class="rows">
	<span class="head">Site</span>
	<div class="axis" bind:clientWidth={width} aria-hidden="true">
		{#each marks as m (m.at)}
			<span class={{ day: m.day }} style:left={pct((m.at - start) / step)}>{m.text}</span>
		{/each}
	</div>
	<span class="head num">In</span><span class="head num">Out</span>
	{#each rows as row (row.site.id)}
		<a class="name" href={pageOf(row.site)}>{row.site.name}</a>
		<div
			class="strip"
			role="img"
			aria-label="{row.site.name}: {gaps(row) === 0 ? 'complete' : `${gaps(row)} cells with a gap`}"
			onpointermove={(e) => move(e, row)}
			onpointerdown={(e) => move(e, row)}
			onpointerleave={(e) => e.pointerType !== 'touch' && (over = null)}
		>
			{#each LANES as lane (lane)}
				<span class={['lane', lane]}>
					{#each stretchesOf(row[lane]) as s (s.from)}
						<i
							class={[s.state, { hatched: s.state === 'unknown' }]}
							style:left={pct(s.from)}
							style:width={pct(s.to - s.from)}
							style:height={s.state === 'part'
								? `${Math.max(12, (s.value ?? 0) * 100)}%`
								: undefined}
						></i>
					{/each}
				</span>
			{/each}
			{#if over?.row === row}<span class="at" style:left={pct(over.i)} style:width={pct(1)}
				></span>{/if}
		</div>
		<span class="num">{share(shareOf(row.in))}</span>
		<span class="num">{share(shareOf(row.out))}</span>
	{/each}
</div>
<p class="key">
	<span><i class="complete"></i> Complete</span>
	<span><i class="part"></i> A part</span>
	<span><i class="silent"></i> Silent</span>
	<span><i class="hatched"></i> Not known</span>
	<span class="ways">Above the line: in. Below: out</span>
</p>

<style>
	.said {
		min-height: 20px;
		margin: 0 0 8px;
		color: var(--ink-secondary);
		font-size: 13px;
		font-variant-numeric: tabular-nums;
	}
	.rows {
		display: grid;
		grid-template-columns: minmax(56px, max-content) minmax(0, 1fr) max-content max-content;
		gap: 4px 12px;
		align-items: center;
	}
	.head {
		color: var(--ink-muted);
		font-size: 12px;
	}
	.num {
		min-width: 40px;
		text-align: right;
		font-size: 12.5px;
		font-variant-numeric: tabular-nums;
	}
	.name {
		display: flex;
		align-items: center;
		min-height: var(--touch);
		color: var(--ink);
		text-decoration: none;
	}
	.name:hover {
		text-decoration: underline;
	}
	.axis {
		position: relative;
		height: 18px;
		overflow: hidden;
		color: var(--ink-muted);
		font-size: 11.5px;
	}
	.axis span {
		position: absolute;
		padding-left: 4px;
		border-left: 1px solid var(--chart-axis);
		white-space: nowrap;
	}
	.axis .day {
		color: var(--ink);
	}
	.strip {
		position: relative;
		display: grid;
		gap: 1px;
		height: 23px;
	}
	.lane {
		position: relative;
		border-radius: 2px;
		overflow: hidden;
	}
	.lane i {
		position: absolute;
		height: 100%;
	}
	/* Both lanes grow away from the line between them. */
	.in i {
		bottom: 0;
	}
	.out i {
		top: 0;
	}
	.complete {
		background: color-mix(in srgb, var(--status-good) 42%, var(--surface));
	}
	.part {
		background: var(--status-warning);
	}
	.lane .silent {
		height: 3px;
	}
	.silent {
		background: var(--status-critical);
	}
	.at {
		position: absolute;
		inset-block: -2px;
		border: 1px solid var(--ink);
		border-radius: 2px;
	}
	.key {
		display: flex;
		flex-wrap: wrap;
		gap: 4px 16px;
		margin: 10px 0 0;
		color: var(--ink-secondary);
		font-size: 12px;
	}
	.key i {
		display: inline-block;
		width: 14px;
		height: 10px;
		vertical-align: -1px;
	}
	.key .part {
		height: 6px;
	}
	.key .silent {
		height: 3px;
		vertical-align: 2px;
	}
	.ways {
		margin-left: auto;
	}
	@media (max-width: 760px) {
		.rows {
			column-gap: 8px;
		}
	}
</style>
