<script lang="ts">
	/**
	 * Hosts by how many others they contacted in their busiest hour, against what is usual for that hour. Both scales count in
	 * tens. A host on the line does what it always does, and the higher it stands over the line, the more unusual it is.
	 */
	import { toAddress } from '#lib/explore/records.ts';
	import { count } from '#lib/format.ts';
	import { nameOf, place, tens, top, type Fan } from './security.ts';

	let { rows }: { rows: readonly Fan[] } = $props();
	let wide = $state(560);
	const HIGH = 330;
	const LEFT = 48;
	const FOOT = 40;
	/** The place of hosts without a usual value. */
	const LOST = 74;
	const NAMED = 4;
	const most = $derived(top(Math.max(...rows.map((f) => Math.max(f.hosts, f.usual ?? 0)))));
	const some = $derived(rows.some((f) => f.usual === null));
	const from = $derived(LEFT + (some ? LOST : 0) + 10);
	const x = $derived((v: number) => from + place(v, most) * (wide - from - 14));
	const y = $derived((v: number) => HIGH - FOOT - place(v, most) * (HIGH - FOOT - 14));
	const dots = $derived(
		rows.map((f) => ({
			f,
			x: f.usual === null ? LEFT + LOST / 2 : x(f.usual),
			y: y(f.hosts),
			odd: f.usual !== null && f.hosts >= 10 * Math.max(1, f.usual)
		}))
	);
	/** The highest ones that stand far enough from each other have their name beside them. */
	const named = $derived.by(() => {
		const out: typeof dots = [];
		for (const d of dots)
			if (
				out.length < NAMED &&
				!out.some((o) => Math.abs(o.y - d.y) < 16 && Math.abs(o.x - d.x) < 150)
			)
				out.push(d);
		return out;
	});
	const says = (f: Fan): string =>
		`${nameOf(f.host)}: ${count(f.hosts)} hosts, usually ${f.usual === null ? 'not known' : count(f.usual)}`;
</script>

<div class="chart" bind:clientWidth={wide}>
	<svg
		width={wide}
		height={HIGH}
		role="img"
		aria-label="Hosts contacted in the busiest hour against the usual number. The list beside it has the same hosts."
	>
		{#each tens(most) as t (t)}
			<line class="rule" x1={LEFT} x2={wide - 14} y1={y(t)} y2={y(t)} />
			<text class="scale" x={LEFT - 8} y={y(t) + 4} text-anchor="end">{count(t)}</text>
			<text class="scale" x={x(t)} y={HIGH - FOOT + 17} text-anchor="middle">{count(t)}</text>
		{/each}
		<line class="usual" x1={x(1)} y1={y(1)} x2={x(most)} y2={y(most)} />
		{#if some}
			<line class="rule" x1={LEFT + LOST} x2={LEFT + LOST} y1={8} y2={HIGH - FOOT} />
			<text class="scale" x={LEFT + LOST / 2} y={HIGH - FOOT + 17} text-anchor="middle">
				not known
			</text>
		{/if}
		<text class="scale" x={(from + wide) / 2} y={HIGH - 5} text-anchor="middle">
			Usual for this hour
		</text>
		{#each dots as d (d.f.host.address)}
			<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
			<circle
				class={{ odd: d.odd }}
				cx={d.x}
				cy={d.y}
				r={d.odd ? 6 : 4.5}
				onclick={() => toAddress(d.f.host.address)}
			>
				<title>{says(d.f)}</title>
			</circle>
		{/each}
		{#each named as d (d.f.host.address)}
			{const back = $derived(d.x > wide - 150)}
			<text
				class="name"
				x={d.x + (back ? -10 : 10)}
				y={d.y + 4}
				text-anchor={back ? 'end' : 'start'}
			>
				{nameOf(d.f.host)}
			</text>
		{/each}
	</svg>
	<p>
		<span class="dot odd"></span> 10 times the usual number, or more
		<span class="dot"></span> less than that
		<span class="dash"></span> as usual
	</p>
</div>

<style>
	.chart {
		min-width: 0;
	}
	svg {
		display: block;
		overflow: visible;
	}
	.rule {
		stroke: var(--chart-grid, var(--border));
	}
	.usual {
		stroke: var(--ink-muted);
		stroke-dasharray: 4 4;
	}
	circle {
		fill: var(--ink-muted);
		fill-opacity: 0.55;
		stroke: var(--surface);
		cursor: pointer;
	}
	circle.odd {
		fill: var(--ink-error);
		fill-opacity: 0.9;
	}
	circle:hover {
		stroke: var(--ink);
		stroke-width: 2;
	}
	.scale {
		fill: var(--ink-muted);
		font-size: 11.5px;
		font-variant-numeric: tabular-nums;
	}
	.name {
		fill: var(--ink);
		font-size: 12.5px;
		font-weight: 600;
		paint-order: stroke;
		stroke: var(--surface);
		stroke-width: 3px;
		pointer-events: none;
	}
	p {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 4px 7px;
		margin: 6px 0 0;
		color: var(--ink-secondary);
		font-size: 12px;
	}
	.dot {
		width: 9px;
		height: 9px;
		margin-left: 8px;
		border-radius: 50%;
		background: var(--ink-muted);
	}
	.dot.odd {
		margin-left: 0;
		background: var(--ink-error);
	}
	.dash {
		width: 18px;
		margin-left: 8px;
		border-top: 2px dashed var(--ink-muted);
	}
</style>
