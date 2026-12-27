<script lang="ts">
	/** A heatmap that is a real table, and one Tab stop. 1 to 5 mark the highest cells. A dot is nothing, a hatch is no data. */
	import { amount, words, type Measure } from '../format.ts';
	import { heatOf } from './heat.ts';
	import HeatKey from './HeatKey.svelte';
	import HeatVoid from './HeatVoid.svelte';
	import { textWidth } from './labels.ts';
	import { isOff, nextCell } from './pick.ts';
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
		/** value[row][column]. null: no data. 0: nothing. undefined: none seen, and the cell stays empty. */
		value: readonly (readonly (number | null | undefined)[])[];
		measure?: Measure;
		/** Small cells without figures, such as hours by weekday. */
		dense?: boolean;
		/** Equal steps of color, for one thing over time. Else each step is a multiple. */
		even?: boolean;
		/** Each row has a scale of its own. */
		byRow?: boolean;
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
		even = false,
		byRow = false,
		picked = [],
		onpick
	}: Props = $props();
	const heat = $derived(heatOf(value, even));
	const own = $derived(byRow ? value.map((row) => heatOf([row], even)) : []);
	const dim = $derived((id: string) => isOff(picked, id));
	/** What a cut left over is no value to narrow to. */
	const can = $derived((r: Head, c: Head) => onpick && r.id !== REST && c.id !== REST);

	/** The least width of a cell for its figure and its mark, in pixels: at full size, and in small type. */
	const [ROOMY, TIGHT] = [57, 43];
	let wide = $state(900);
	/** The width of a cell, by the styles below: the names of the rows have 22%, and 2 px are between the cells. */
	const cell = $derived(((wide - 2 * (cols.length + 2)) * 0.78) / Math.max(1, cols.length));
	/** Without room for the figures the colors and the marks say it, and the table of the panel has the numbers. */
	const figures = $derived(!dense && cell >= TIGHT);
	const fits = $derived((name: string) => textWidth(name, cell < ROOMY ? 11.5 : 12) + 2 <= cell);
	const shown = $derived((h: Head) => (!dense && fits(h.name) ? h.name : (h.short ?? h.name)));
	/** Names that lie on each other stand up. */
	const up = $derived(dense ? !even : !cols.every((c) => fits(shown(c))));

	/** What a person can open or choose: the page of a row, and each cell with an amount. */
	const stops = $derived(
		rows.flatMap((r, i) => [
			...(r.href ? [`${r.id}/`] : []),
			...cols.filter((c, k) => value[i]?.[k] && can(r, c)).map((c) => `${r.id}/${c.id}`)
		])
	);
	let last = $state('');
	const stop = $derived(stops.includes(last) ? last : stops[0]);
	function move(e: KeyboardEvent): void {
		const next = nextCell(e.target as Element, e.key);
		next?.focus();
		if (next) e.preventDefault();
	}
</script>

{#snippet head(h: Head)}
	{const brief = $derived(dense || shown(h) !== h.name)}
	<span class={['long', { 'sr-only': brief }]}>{h.name}</span>{#if brief}<span
			class="short"
			aria-hidden="true"
		>
			{shown(h)}
		</span>{/if}
{/snippet}
{#snippet inside(v: number, place: number)}
	{#if place > 0}<b>{place}</b>{/if}
	{#if figures}{const a = $derived(amount(v, measure))}<span>
			{a.n}<small>{a.u[0]}</small>
		</span>{/if}
{/snippet}

<div bind:clientWidth={wide}>
	<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
	<table class={{ dense, up, tight: !dense && cell < ROOMY }} onkeydown={move}>
		<caption class="sr-only">{caption}</caption>
		<thead>
			<tr>
				<th scope="col">
					<span class={{ 'sr-only': dense }}>{rowHead}</span>
				</th>{#each cols as c (c.id)}<th class={{ dim: dim(c.id) }} scope="col" title={c.name}>
						{@render head(c)}
					</th>{/each}
			</tr>
		</thead>
		<tbody>
			{#each rows as r, i (r.id)}
				<tr>
					<th scope="row" title={r.name}>
						{#if r.href}<a
								href={r.href}
								tabindex={stop === `${r.id}/` ? 0 : -1}
								onfocus={() => (last = `${r.id}/`)}
							>
								{r.name}
							</a>{:else if dense}{@render head(r)}{:else}{r.name}{/if}
					</th>
					{#each cols as c, k (c.id)}
						{const v = $derived(value[i]?.[k])}
						<td class={{ dim: dim(c.id) }}>
							{#if !v}<HeatVoid value={v as 0 | null | undefined} of="{r.name}, {c.name}" />
							{:else}
								{const step = $derived((own[i] ?? heat).step(v))}
								{const key = $derived(`${r.id}/${c.id}`)}
								<svelte:element
									this={can(r, c) ? 'button' : 'span'}
									role={can(r, c) ? undefined : 'none'}
									class="cell"
									title="{r.name}, {c.name}: {words(v, measure)}"
									style:background="var(--heat-{step})"
									style:color="var(--heat-{step}-on)"
									tabindex={can(r, c) ? (stop === key ? 0 : -1) : undefined}
									onfocus={() => (last = key)}
									onclick={can(r, c) ? () => onpick?.(r.id, c.id) : undefined}
								>
									{@render inside(v, heat.rank(i, k))}{#if !figures}<span class="sr-only">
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
<HeatKey
	heat={byRow ? undefined : heat}
	{measure}
	hatch={value.some((row) => row.some((v) => v === null))}
	empty={value.some((row) => row.some((v) => v === undefined))}
/>

<style>
	table {
		--high: max(25px, var(--touch));
		--round: 3px;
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
	}
	th a:not(:hover) {
		text-decoration: none;
	}
	.cell {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 5px;
		width: 100%;
		height: var(--high);
		padding: 0;
		border: 0;
		border-radius: var(--round);
		font-variant-numeric: tabular-nums;
		font-weight: 600;
	}
	.cell small {
		font-weight: 400;
		margin-left: 1px;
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
		--high: 20px;
		--round: 2px;
		border-spacing: 1.5px;
	}
	.dense th:first-child {
		width: 36px;
	}
	.dense thead th {
		font-size: 11px;
		overflow: visible;
	}
	/* Hours are short words. Other names would lie on each other. */
	.up th:first-child {
		width: 22%;
	}
	.up thead th {
		vertical-align: bottom;
	}
	.up thead th:not(:first-child) span {
		writing-mode: vertical-rl;
		rotate: 180deg;
		padding-top: 2px;
	}
	.tight,
	.tight thead th {
		font-size: 11.5px;
	}
	.tight .cell {
		gap: 1px;
		letter-spacing: -0.03em;
	}
	.tight b {
		width: 11px;
		border-radius: 2px;
	}
	@media (max-width: 760px) {
		.dense thead th {
			font-size: 10px;
			letter-spacing: -0.03em;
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
