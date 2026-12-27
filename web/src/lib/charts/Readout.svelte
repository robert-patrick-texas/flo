<script lang="ts">
	/** The key that is also the table: the average at rest, and one moment under the pointer. */
	import { MediaQuery } from 'svelte/reactivity';
	import { amount, isRate } from '../format.ts';
	import { when } from '../time.ts';
	import { textWidth } from './labels.ts';
	import { adds, isOff } from './pick.ts';
	import { fill, inTurn, shorts, type Band, type Series } from './series.ts';
	import { modeOf, valuesOf, type Dir, type Mode } from './stack.ts';

	interface Props {
		series: Series;
		at?: number | null;
		mode?: Mode;
		picked?: readonly string[];
		/** The band under the pointer, here or in the chart. */
		over?: string | null;
		onpick?: (key: string, name: string, add: boolean) => void;
	}
	let {
		series,
		at = null,
		mode = 'both',
		picked = [],
		over = $bindable(null),
		onpick
	}: Props = $props();

	const HEADS: Record<Dir, string> = { in: '↑ In', out: '↓ Out', sum: 'In and out' };
	const drawn = $derived(modeOf(series, mode));
	const dirs = $derived<Dir[]>(
		drawn === 'both' ? ['in', 'out'] : [drawn === 'total' ? 'sum' : drawn]
	);
	function value(b: Band, dir: Dir): number | null {
		if (at !== null) return valuesOf(b, dir)[at] ?? null;
		if (dir !== 'sum') return b.mean[dir];
		return b.mean.in === null || b.mean.out === null ? null : b.mean.in + b.mean.out;
	}
	/** A phone has a row for each name. */
	const phone = new MediaQuery('max-width: 760px');
	/** A column of amounts, the square of a name, the sides of a column, and the head. All in pixels. */
	const [AMOUNTS, SQUARE, SIDES, HEAD] = [67, 15, 10, 114];
	let wide = $state(1200);
	const needs = $derived(
		series.bands.reduce(
			(sum, b) => sum + SIDES + Math.max(AMOUNTS, SQUARE + textWidth(b.name, 12.5)),
			HEAD + SIDES + AMOUNTS
		)
	);
	/** Without room for all of them the names are cut, each so that it still says which one it is. */
	const names = $derived.by(() => {
		const all = series.bands.map((b) => b.name);
		if (phone.current || needs <= wide) return all;
		const each = (wide - HEAD - SIDES - AMOUNTS) / all.length - SIDES - SQUARE;
		let cut = all;
		for (let most = 40; most >= 7 && cut.some((n) => textWidth(n, 12.5) > each); most--)
			cut = shorts(all, most);
		return cut;
	});
	const point = (b: Band) => ({
		onpointerenter: () => void (over = b.key),
		onpointerleave: () => void (over = null),
		onfocus: () => void (over = b.key),
		onblur: () => void (over = null)
	});
	const can = (b: Band): boolean => onpick !== undefined && b.key !== 'other' && b.key !== 'total';
</script>

{#snippet number(v: number | null)}
	{#if v === null}<span class="u">no data</span>{:else}{const a = $derived(
			amount(v, series.measure)
		)}<span class="n">{a.n}</span><span class="u">
			<span aria-hidden="true">{a.u[0]}</span><span class="sr-only">{a.u}</span>
		</span>{/if}
{/snippet}

{#snippet cells(b: Band, name: string)}
	<span class="t" title={b.name}>
		{#if b.key !== 'total' && !inTurn(b.slot)}<i style:background={fill(b.slot)}
			></i>{/if}{#if name !== b.name}<span aria-hidden="true">{name}</span><span class="sr-only">
				{b.name}
			</span>{:else}{b.name}{/if}
	</span>
	{#each dirs as d (d)}<span class="v">{@render number(value(b, d))}</span>{/each}
{/snippet}

<div
	class="readout"
	role="group"
	aria-label="Values"
	style:--rows={dirs.length}
	bind:clientWidth={wide}
>
	<div class="col head">
		<span class="t" data-widest={when(series.time(0))}>
			{at !== null ? when(series.time(at)) : isRate(series.measure) ? 'Average' : 'Whole period'}
		</span>
		{#each dirs as d (d)}<span>{HEADS[d]}</span>{/each}
	</div>
	{#each series.bands as b, i (b.key)}
		{const name = $derived(names[i] ?? b.name)}
		{#if can(b)}
			<button
				class={['col', { off: isOff(picked, b.key), over: over === b.key }]}
				{...point(b)}
				aria-pressed={picked.includes(b.key)}
				onclick={(e) => onpick?.(b.key, b.name, adds(e))}
			>
				{@render cells(b, name)}
			</button>
		{:else}
			<div
				class={['col', { off: picked.length > 0, over: over === b.key }]}
				role="presentation"
				{...point(b)}
			>
				{@render cells(b, name)}
			</div>
		{/if}
	{/each}
	{#if series.bands.length > 1}
		<div class="col total">{@render cells(series.total, series.total.name)}</div>
	{/if}
</div>

<style>
	.readout {
		display: flex;
		gap: 2px;
		margin: 0 0 10px;
		font-size: 12.5px;
		line-height: 19px;
	}
	.col {
		flex: 1 1 auto;
		display: grid;
		grid-template-rows: 20px repeat(var(--rows), 19px);
		justify-items: start;
		padding: 4px 3px 3px;
		border: 1px solid transparent;
		border-radius: var(--radius-small);
		background: none;
		text-align: left;
		color: var(--ink);
		/* Beside long names a short one keeps room for its amounts. */
		min-width: min(72px, 8%);
	}
	.over {
		background: var(--surface-alt);
		box-shadow: inset 0 2px var(--ink-muted);
	}
	button.col[aria-pressed='true'] {
		border-color: var(--edge-control);
		background: var(--surface-alt);
	}
	.head {
		flex: none;
		color: var(--ink-secondary);
		padding-left: 0;
	}
	.head .t {
		font-weight: 600;
		color: var(--ink);
		font-variant-numeric: tabular-nums;
	}
	/* Room for a time before the pointer comes, so that no column moves when it does. */
	.head .t::before {
		content: attr(data-widest);
		display: block;
		height: 0;
		padding-right: 5px;
		visibility: hidden;
	}
	.t {
		white-space: nowrap;
		color: var(--ink-secondary);
		overflow: hidden;
		text-overflow: ellipsis;
		max-width: 100%;
	}
	.t i {
		display: inline-block;
		width: 9px;
		height: 9px;
		border-radius: 2px;
		margin-right: 6px;
	}
	.v {
		padding-left: 15px;
		white-space: nowrap;
		font-variant-numeric: tabular-nums;
	}
	.total {
		border-left: 1px solid var(--border);
		border-radius: 0;
	}
	.total .v,
	.total .t {
		padding-left: 0;
		font-weight: 600;
		color: var(--ink);
	}
	.n {
		font-weight: 600;
	}
	.u {
		color: var(--ink-muted);
		margin-left: 2px;
		font-weight: 400;
	}
	.off,
	.off .t {
		color: var(--ink-muted);
	}
	.off i {
		opacity: 0.4;
	}
	@media (max-width: 760px) {
		/* On a phone the picture comes first and the numbers follow it. */
		.readout {
			flex-direction: column;
			gap: 0;
			order: 2;
			margin: 10px 0 0;
		}
		.col,
		.head {
			grid-template: max(26px, var(--touch)) / minmax(0, 1fr) repeat(var(--rows), 72px);
			align-items: center;
			width: 100%;
			padding: 0 6px 0 2px;
			flex: none;
			border-radius: 4px;
		}
		.col > :not(.t) {
			justify-self: end;
			padding: 0;
		}
		.total {
			border: 0;
			border-top: 1px solid var(--border);
		}
	}
</style>
