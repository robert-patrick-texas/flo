<script lang="ts">
	/** How full one circuit was, as the page Capacity has it: one circuit has the same figures everywhere. */
	import { useGet } from '../ask/ask.ts';
	import { api } from '../api/client.ts';
	import Said from '../frame/Said.svelte';
	import { focus } from '../state/focus.svelte.ts';
	import ChartPanel from './ChartPanel.svelte';
	import { MEANS, overWords, rateOf, wayOf } from './use.ts';
	import UseBars from './UseBars.svelte';

	/** part: the page shows a part of the line only. */
	let { id, part }: { id: string; part: boolean } = $props();
	const body = $derived({
		time: focus.time,
		selection: [{ field: 'circuit', op: 'is' as const, values: [id] }]
	});
	const uses = useGet(
		() => ['capacity', 'circuits', body],
		(signal) => api.POST('/capacity/circuits', { body, signal })
	);
</script>

<ChartPanel title="How full it was" height={150} ask={uses}>
	{#snippet children(a)}
		{const u = $derived(a.items[0])}
		{#if u}
			{const [up, down] = $derived([wayOf(u, 'in'), wayOf(u, 'out')])}
			<UseBars {up} {down} rate={rateOf(u)} />
			<p>
				{#if overWords(up, down)}<b>{overWords(up, down)}.</b>{/if}
				{#if part}This is all of the line, and not only what is chosen.{/if}
				{MEANS}
				{u.from_counters
					? 'The interface counted this, with its framing: the chart shows the packets alone.'
					: 'This is from flows: the line carries a little more.'}
			</p>
		{:else}<Said
				nothing="Nobody measures this circuit: it is disabled, or it has no interface."
			/>{/if}
	{/snippet}
</ChartPanel>

<style>
	p {
		margin: 10px 0 0;
		color: var(--ink-muted);
		font-size: 12.5px;
		line-height: 17px;
	}
</style>
