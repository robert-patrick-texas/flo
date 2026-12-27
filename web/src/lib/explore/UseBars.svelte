<script lang="ts">
	/** How full a line was, each way: the bar is the 95th percentile, the mark is the highest mean. */
	import Load from '../charts/Load.svelte';
	import Track from '../charts/Track.svelte';
	import { words } from '../format.ts';
	import type { LineUse } from './use.ts';

	/** Where nobody has said how fast it is, there are amounts, and no shares. */
	let { use }: { use: Pick<LineUse, 'in' | 'out'> } = $props();
	const ways = $derived([
		{ name: '↑ In', of: use.in, stripe: false },
		{ name: '↓ Out', of: use.out, stripe: true }
	]);
	const share = (v: number | null, rate: number): number | null =>
		v === null || rate <= 0 ? null : v / rate;
</script>

<ul>
	{#each ways as w (w.name)}
		{const p95 = $derived(share(w.of.p95, w.of.rate))}
		{const peak = $derived(share(w.of.peak, w.of.rate))}
		<li>
			<span class="way">{w.name}</span>
			<b>
				{#if p95 !== null}<Load share={p95} />{:else}{words(w.of.p95)}{/if}
			</b>
			<span class="track"><Track bar={p95} mark={peak} stripe={w.stripe} /></span>
			<small>
				{#if w.of.rate > 0}<span>{words(w.of.p95)} of {words(w.of.rate)}.</span>{/if}
				<span>
					Highest: {#if peak !== null}<Load share={peak} />,{/if}
					{words(w.of.peak)}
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
	small {
		display: flex;
		flex-wrap: wrap;
		gap: 0 6px;
		color: var(--ink-secondary);
		font-size: 12.5px;
		font-variant-numeric: tabular-nums;
	}
</style>
