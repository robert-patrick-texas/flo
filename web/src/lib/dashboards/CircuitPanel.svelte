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
	/** One circuit with its two bars, and the title with the last line. */
	const ROW = 68;
	const AROUND = 90;
	const body = $derived(focusOf(panel, focus.ask()));
	const uses = useGet(
		() => ['circuit-use', body],
		(signal) => api.POST('/capacity/circuits', { body, signal })
	);
	const fits = $derived(Math.max(1, Math.floor((height - AROUND) / ROW)));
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
		{#each a.items.slice(0, fits) as u (u.circuit.id)}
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
		{/each}
		{#if a.items.length > fits}
			<p class="more">{moreOf(a.items.slice(fits))}</p>
		{/if}
	{/snippet}
</Panel>

<style>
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
