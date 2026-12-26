<script lang="ts">
	/** A heatmap that is a real table. 1 to 5 mark the highest cells. A dot is nothing, and a hatch is no data. */
	import { amount, words, type Measure } from '../format.ts';
	import { heatOf } from './heat.ts';
	import { isOff } from './pick.ts';
	import { REST } from './series.ts';

	interface Head {
		id: string;
		name: string;
		short?: string;
		href?: string | undefined;
	}
	interface Props {
		caption: string;
		rowHead?: string;
		rows: readonly Head[];
		cols: readonly Head[];
		/** value[row][column]. null: no data. 0: nothing. */
		value: readonly (readonly (number | null)[])[];
		measure?: Measure;
		/** Small cells without figures, such as hours by weekday. */
		dense?: boolean;
		/** The chosen columns. */
		picked?: readonly string[];
		onpick?: (row: string, col: string) => void;
	}
	let {
		caption,
		rowHead = '',
		rows,
		cols,
		value,
		measure = 'bits_per_second',
		dense = false,
		picked = [],
		onpick
	}: Props = $props();
	const heat = $derived(heatOf(value, dense));
	const dim = $derived((id: string) => isOff(picked, id));
	/** What a cut left over is no value to narrow to. */
	const can = $derived((r: Head, c: Head) => onpick && r.id !== REST && c.id !== REST);
</script>

{#snippet inside(v: number, place: number)}
	{#if place > 0}<b>{place}</b>{/if}
	{#if !dense}{const a = $derived(amount(v, measure))}<span>{a.n}<small>{a.u[0]}</small></span>{/if}
{/snippet}

<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
<div class="scroll" tabindex={dense ? undefined : 0} role="region" aria-label={caption}>
	<table class={{ dense }}>
		<caption class="sr-only">{caption}</caption>
		<thead>
			<tr>
				<th scope="col">{rowHead}</th>{#each cols as c (c.id)}<th
						class={{ dim: dim(c.id) }}
						scope="col"
					>
						<span class="long">{c.name}</span><span class="short" aria-hidden="true">
							{c.short ?? c.name}
						</span>
					</th>{/each}
			</tr>
		</thead>
		<tbody>
			{#each rows as r, i (r.id)}
				<tr>
					<th scope="row">
						{#if r.href}<a href={r.href}>{r.name}</a>{:else}{r.name}{/if}
					</th>
					{#each cols as c, k (c.id)}
						{const v = $derived(value[i]?.[k])}
						<td class={{ dim: dim(c.id) }}>
							{#if v == null}
								<span class="void hatched" title="{r.name}, {c.name}: no data">
									<span class="sr-only">no data</span>
								</span>
							{:else if v === 0}
								<span class="void dot"><span class="sr-only">0</span></span>
							{:else}
								{const step = $derived(heat.step(v))}
								<svelte:element
									this={can(r, c) ? 'button' : 'span'}
									role={can(r, c) ? undefined : 'none'}
									class="cell"
									title="{r.name}, {c.name}: {words(v, measure)}"
									style:background="var(--heat-{step})"
									style:color="var(--heat-{step}-on)"
									onclick={can(r, c) ? () => onpick?.(r.id, c.id) : undefined}
								>
									{@render inside(v, heat.rank(i, k))}{#if dense}<span class="sr-only">
											{words(v, measure)}
										</span>{/if}
								</svelte:element>
							{/if}
						</td>
					{/each}
				</tr>
			{/each}
		</tbody>
	</table>
</div>
<p class="key">
	<span>Low</span><span class="ramp">
		{#each [1, 2, 3, 4, 5, 6, 7, 8, 9] as n (n)}<i style:background="var(--heat-{n})"></i>{/each}
	</span><span>High, {words(heat.high, measure)}</span>
	<span class="rank"><b>1</b> to <b>5</b> mark the highest</span>
</p>

<style>
	.scroll {
		overflow-x: auto;
	}
	.scroll:focus-visible {
		outline: 2px solid var(--focus-ring);
	}
	table {
		border-collapse: separate;
		border-spacing: 2px;
		width: 100%;
		table-layout: fixed;
		background: none;
		font-size: 12.5px;
	}
	th,
	td {
		border: 0;
		padding: 0;
		background: none;
	}
	thead th {
		font-weight: 400;
		color: var(--ink-secondary);
		font-size: 12px;
		text-align: center;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
		padding-bottom: 2px;
	}
	th:first-child {
		text-align: left;
		width: 22%;
		font-weight: 400;
		color: var(--ink);
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
		padding-right: 8px;
	}
	th a {
		color: inherit;
		text-decoration: none;
	}
	th a:hover {
		text-decoration: underline;
	}
	.cell,
	.void {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 5px;
		width: 100%;
		height: max(25px, var(--touch));
		padding: 0;
		border: 0;
		border-radius: 3px;
		font-variant-numeric: tabular-nums;
		font-weight: 600;
	}
	.cell small {
		font-weight: 400;
		margin-left: 1px;
	}
	.dot::after {
		content: '';
		width: 3px;
		height: 3px;
		border-radius: 50%;
		background: var(--chart-axis);
	}
	b {
		display: inline-grid;
		place-items: center;
		width: 16px;
		height: 16px;
		border-radius: 50%;
		background: var(--ink);
		color: var(--surface);
		font-size: 10.5px;
		font-weight: 700;
		line-height: 1;
	}
	/* A column that is not chosen loses its colors and keeps its numbers. */
	th.dim {
		color: var(--ink-muted);
	}
	.dim .cell {
		background: var(--surface-alt) !important;
		color: var(--ink-muted) !important;
	}
	.dim b {
		background: var(--ink-muted);
	}
	.dense {
		border-spacing: 1.5px;
	}
	.dense th:first-child {
		width: 36px;
	}
	.dense :is(.cell, .void) {
		height: 20px;
		border-radius: 2px;
	}
	.dense thead th {
		font-size: 11px;
		overflow: visible;
	}
	.key {
		display: flex;
		flex-wrap: wrap;
		gap: 4px 10px;
		align-items: center;
		margin: 8px 0 0;
		font-size: 12px;
		color: var(--ink-secondary);
		font-variant-numeric: tabular-nums;
	}
	.ramp {
		display: flex;
	}
	.ramp i {
		width: 14px;
		height: 9px;
	}
	.rank {
		margin-left: auto;
	}
	.short {
		display: none;
	}
	@media (max-width: 760px) {
		.long {
			position: absolute;
			clip-path: inset(50%);
			width: 1px;
			overflow: hidden;
		}
		.short {
			display: inline;
		}
		table:not(.dense) {
			border-spacing: 1px;
			font-size: 10.5px;
			letter-spacing: -0.03em;
		}
		table:not(.dense) thead th:not(:first-child) {
			vertical-align: bottom;
		}
		table:not(.dense) .short {
			writing-mode: vertical-rl;
			rotate: 180deg;
			padding-top: 2px;
		}
		table:not(.dense) b {
			display: none;
		}
		th:first-child {
			width: 22%;
		}
		.dense th:first-child {
			width: 30px;
			padding: 0;
		}
		.dense b {
			width: 11px;
			height: 14px;
			border-radius: 2px;
			font-size: 9px;
		}
	}
</style>
