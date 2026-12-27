<script lang="ts">
	/** The fullest circuits against their rate. */
	import { api, type Schema } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import Circuit from '../charts/Circuit.svelte';
	import Panel from '../frame/Panel.svelte';
	import { pageAt } from '../entity/open.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { fullOf, detailOf, moreOf, ofCircuits, oneRate, wayOf } from './circuits.ts';
	import type { Panel as Stored } from './looks.ts';
	import { focusOf, noteOf } from './panels.ts';

	let { panel, height, full }: { panel: Stored; height: number; full?: string } = $props();
	/** One circuit with its two bars, the lowest one, and the title with the last line. */
	const ROW = 68;
	const LOWEST = 56;
	const AROUND = 90;
	const body = $derived(focusOf(panel, focus.ask()));
	const uses = useGet(
		() => ['circuit-use', body],
		(signal) => api.POST('/capacity/circuits', { body, signal })
	);
	const most = $derived(Math.max(1, Math.floor((height - AROUND) / LOWEST)));
	/** The words beside the bars take one to four lines. So each is measured, and more of them can have room. */
	let high = $state<number[]>([]);
	const fits = $derived.by(() => {
		let used = AROUND;
		const over = high.slice(0, most).findIndex((h) => (used += h) > height);
		if (high.length === 0) return Math.max(1, Math.floor((height - AROUND) / ROW));
		return Math.max(1, over < 0 ? Math.min(most, high.length) : over);
	});
	const note = $derived(noteOf(panel, uses.data?.info));
	type Use = Schema['CircuitUse'];
	const link = (u: Use): { href: string } | Record<string, never> => {
		const href = pageAt('interface', String(u.circuit.interface_id));
		return href ? { href } : {};
	};
</script>

<Panel
	title={panel.title}
	{note}
	ask={uses}
	{height}
	pin={{ source: 'listCircuitUse', ask: () => ({ ...body }) }}
	empty={(a) => a.items.length === 0}
	table={(a) => ofCircuits(a.items)}
	{...full ? { full } : {}}
>
	{#snippet children(a)}
		{#each a.items.slice(0, Math.max(fits, most)) as u, i (u.circuit.id)}
			<div class={['row', { over: i >= fits }]} bind:offsetHeight={high[i]}>
				{#if oneRate(u)}
					<Circuit
						name={u.circuit.name}
						detail={detailOf(u)}
						rate={u.in.rate > 0 ? u.in.rate : null}
						in={{ p95: u.in.p95, peak: u.in.peak }}
						out={{ p95: u.out.p95, peak: u.out.peak }}
						full={fullOf(u)}
						{...link(u)}
					/>
				{:else}
					<!-- The bars of a circuit have one rate for both ways. -->
					<p class="two">
						<b>{u.circuit.name}</b>
						<small>{detailOf(u)}</small>
						<span>↑ In {wayOf(u.in)}</span>
						<span>↓ Out {wayOf(u.out)}</span>
					</p>
				{/if}
			</div>
		{/each}
		{#if a.items.length > fits}
			<p class="more">{moreOf(a.items.slice(fits))}</p>
		{/if}
	{/snippet}
</Panel>

<style>
	.row {
		display: flow-root;
	}
	.row + .row:has(> :global(.circuit)) {
		border-top: 1px solid var(--border);
	}
	/* Only to be measured. */
	.over {
		position: absolute;
		inset: 0 0 auto;
		visibility: hidden;
	}
	p {
		margin: 8px 0 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
	.two {
		display: flex;
		flex-wrap: wrap;
		gap: 0 14px;
		font-variant-numeric: tabular-nums;
	}
	.two b {
		color: var(--ink);
		font-size: 13px;
	}
</style>
