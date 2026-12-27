<script lang="ts">
	/** How full a line was, each way: the bar is the 95th percentile, the mark is the highest mean. */
	import { load, SIGN } from '../charts/circuit.ts';
	import { percent, words } from '../format.ts';
	import type { Use } from './use.ts';

	interface Props {
		up: Use;
		down: Use;
		/** null: nobody has said how fast it is. Then there are amounts, and no shares. */
		rate: { in: number; out: number } | null;
	}
	let { up, down, rate }: Props = $props();
	const ways = $derived([
		{ name: '↑ In', use: up, rate: rate?.in, stripe: false },
		{ name: '↓ Out', use: down, rate: rate?.out, stripe: true }
	]);
	const share = (v: number | null, of: number | undefined): number | null =>
		v === null || !of ? null : v / of;
	const wide = (s: number): string => `${Math.min(100, s * 100)}%`;
</script>

{#snippet part(s: number)}
	{const l = $derived(load(s))}
	<span class={l}>
		{#if SIGN[l]}<span aria-hidden="true">{SIGN[l]}&nbsp;</span>{/if}{percent(s)}
	</span>
{/snippet}

<ul>
	{#each ways as w (w.name)}
		{const p95 = $derived(share(w.use.p95, w.rate))}
		{const peak = $derived(share(w.use.peak, w.rate))}
		<li>
			<span class="way">{w.name}</span>
			<b>
				{#if p95 !== null}{@render part(p95)}{:else}{words(w.use.p95)}{/if}
			</b>
			<span class="track" aria-hidden="true">
				{#if p95 !== null}<i class={{ stripe: w.stripe }} style:width={wide(p95)}></i>{/if}
				{#if peak !== null}<em style:left={wide(peak)}></em>{/if}
			</span>
			<small>
				{#if w.rate}<span>{words(w.use.p95)} of {words(w.rate)}.</span>{/if}
				<span>
					Highest: {#if peak !== null}{@render part(peak)},{/if}
					{words(w.use.peak)}
				</span>
			</small>
		</li>
	{/each}
</ul>

<style>
	ul {
		display: grid;
		gap: 14px;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	li {
		display: grid;
		grid-template-columns: auto 1fr;
		gap: 5px 12px;
		align-items: baseline;
	}
	.way {
		color: var(--ink-secondary);
		font-size: 13px;
	}
	b {
		text-align: right;
		font-size: 17px;
		line-height: 22px;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
	}
	.track,
	small {
		grid-column: 1 / -1;
	}
	.track {
		position: relative;
		height: 9px;
		border-radius: 2px;
		background: color-mix(in srgb, var(--ink) 8%, transparent);
	}
	i {
		--c: var(--flow-in);
		display: block;
		height: 100%;
		border-radius: 0 2px 2px 0;
		background: var(--c);
	}
	em {
		position: absolute;
		top: -3px;
		bottom: -3px;
		width: 2px;
		background: var(--ink);
	}
	small {
		display: flex;
		flex-wrap: wrap;
		gap: 0 6px;
		color: var(--ink-secondary);
		font-size: 12.5px;
		font-variant-numeric: tabular-nums;
	}
	.nearly {
		color: var(--ink-warning);
		font-weight: 600;
	}
	.full {
		color: var(--ink-error);
		font-weight: 600;
	}
</style>
