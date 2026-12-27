<script lang="ts">
	/** A ranking. The length of the whole bar is the figure beside it: solid is inbound, striped is outbound. */
	import { amount, both, inAndOut, type Measure, type Value } from '../format.ts';
	import { textWidth } from './labels.ts';
	import Open from './Open.svelte';
	import { adds, isOff } from './pick.ts';
	import { colorOf, type Ranked } from './series.ts';
	import SmallLine from './SmallLine.svelte';

	interface Props {
		rows: readonly Ranked[];
		measure?: Measure;
		picked?: readonly string[];
		/** What the ranking cut off: restWords(answer). */
		rest?: string | undefined;
		/** Bars without a direction, such as a number of hosts. */
		single?: boolean;
		size?: number;
		onpick?: (id: string, name: string, add: boolean) => void;
		/** The page of a row. */
		href?: (id: string) => string | undefined;
		/** Opens the page of a row that has no link: a host. */
		onopen?: ((id: string) => void) | undefined;
	}
	let {
		rows,
		measure = 'bits_per_second',
		picked = [],
		rest,
		single = false,
		size = 1,
		onpick,
		href,
		onopen
	}: Props = $props();
	const top = $derived(Math.max(1e-9, ...rows.map(both)));
	/** One direction is known and the other is not: the figure says which one it is. */
	const only = (r: Ranked): string =>
		r.in === null ? (r.out == null ? '' : 'out only') : r.out === null ? 'in only' : '';
	/** One host can stand on both sides, so the two figures stay apart. */
	const apart = (r: Ranked): boolean => measure === 'hosts' && r.in != null && r.out != null;
	const nameOf = (r: Ranked): string => (r.detail ? `${r.name} ${r.detail}` : r.name);
	/** The room of the longest name, with its square. */
	const long = $derived(
		Math.max(0, ...rows.map((r) => textWidth(nameOf(r), 13 * size))) + 20 * size
	);
	const wide = $derived((v: Value) => `${((v ?? 0) / top) * 100}%`);
</script>

{#snippet inside(r: Ranked)}
	<span class="name" title={nameOf(r)}>
		{#if r.slot !== undefined}<i class="dot" style:background={colorOf(r)}
			></i>{/if}{r.name}{#if r.detail}&nbsp;<small>{r.detail}</small>{/if}
	</span>
	<span class="bars" style:--c={colorOf(r)}>
		<i style:width={wide(r.in)}></i>{#if !single && r.out != null}<i
				class="stripe"
				style:width={wide(r.out)}
			></i>{/if}
	</span>
	{#if r.trend}<span class="trend"><SmallLine values={r.trend} /></span>{/if}
	<span class="figure">
		{#if r.in == null && r.out == null}<small class="none">
				no data
			</small>{:else if apart(r)}{inAndOut(r, measure)}{:else}{const a = $derived(
				amount(both(r), measure)
			)}{a.n}{#if a.u !== ''}<small>
					&nbsp;{a.u}
				</small>{/if}{#if only(r)}<small>&nbsp;{only(r)}</small>{/if}{/if}
	</span>
{/snippet}

<ol style:--s={size} style:--rows={rows.length} style:--name="{long}px">
	{#each rows as r (r.id)}
		<li>
			{#if onpick}
				<button
					class={['row', { off: isOff(picked, r.id) }]}
					aria-pressed={picked.includes(r.id)}
					title={single ? undefined : inAndOut(r, measure)}
					onclick={(e) => onpick(r.id, r.name, adds(e))}
				>
					{@render inside(r)}
				</button>
			{:else}<div class="row">{@render inside(r)}</div>{/if}
			<Open href={href?.(r.id)} onclick={onopen && (() => onopen(r.id))} name={r.name} />
		</li>
	{/each}
</ol>
{#if !single || rest}
	<p class="key">
		{#if !single}<span><i></i>In</span><span><i class="stripe"></i>Out</span>{/if}
		{#if rest}<b>{rest}</b>{/if}
	</p>
{/if}

<style>
	/* The rows share the height that the panel beside them needs, up to a limit. */
	ol {
		list-style: none;
		margin: 0;
		padding: 0;
		flex: 1;
		display: grid;
		grid-auto-rows: minmax(auto, 1fr);
		max-height: calc(var(--rows) * max(35px * var(--s), var(--touch)));
	}
	li {
		display: grid;
		position: relative;
	}
	.row {
		display: grid;
		/* A long name takes room from the bars: its end can be all that tells two rows apart. */
		grid-template-columns: minmax(96px, max(34%, min(60%, var(--name)))) minmax(0, 1fr) auto auto;
		gap: 12px;
		align-items: center;
		width: calc(100% + 12px);
		min-height: max(27px * var(--s), var(--touch));
		padding: 0 6px;
		margin: 0 -6px;
		border: 0;
		border-radius: 4px;
		background: none;
		text-align: left;
		color: var(--ink);
		font-size: calc(13px * var(--s));
	}
	.bars,
	.trend {
		transition: opacity 160ms var(--ease);
	}
	button.row:hover {
		background: var(--surface-alt);
	}
	button[aria-pressed='true'] {
		background: var(--fill-selected);
		font-weight: 600;
	}
	/* What is not chosen steps back, and its words can still be read. */
	.off {
		color: var(--ink-muted);
	}
	.off :is(.bars, .trend, .dot) {
		opacity: 0.4;
	}
	.name {
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.name small {
		color: var(--ink-muted);
		margin-left: 4px;
		font-size: 0.92em;
		font-weight: 400;
	}
	.dot {
		display: inline-block;
		width: 0.7em;
		height: 0.7em;
		border-radius: 2px;
		margin-right: 7px;
	}
	.bars {
		display: flex;
		gap: 1px;
	}
	.bars i {
		display: block;
		height: calc(10px * var(--s));
		min-width: 1px;
		background: var(--c);
		transition: width 220ms var(--ease);
	}
	.bars i:last-child {
		border-radius: 0 2px 2px 0;
	}
	.figure {
		min-width: calc(66px * var(--s));
		font-variant-numeric: tabular-nums;
		font-weight: 600;
	}
	.figure small {
		font-size: 0.92em;
		color: var(--ink-muted);
		font-weight: 400;
	}
	.key {
		display: flex;
		gap: 14px;
		margin: 8px 0 0;
		font-size: 12px;
		color: var(--ink-secondary);
		--c: var(--flow-in);
	}
	.key i {
		display: inline-block;
		width: 16px;
		height: 9px;
		margin-right: 6px;
		background: var(--c);
	}
	.key b {
		margin-left: auto;
		font-weight: 400;
		font-variant-numeric: tabular-nums;
	}
	@media (max-width: 760px) {
		.trend {
			display: none;
		}
	}
</style>
