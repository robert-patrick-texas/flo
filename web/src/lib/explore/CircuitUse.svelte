<script lang="ts">
	/** How full one circuit was, as the page Capacity has it: one circuit has the same figures everywhere. */
	import { useGet } from '../ask/ask.ts';
	import { api } from '../api/client.ts';
	import Said from '../frame/Said.svelte';
	import { focus } from '../state/focus.svelte.ts';
	import ChartPanel from './ChartPanel.svelte';
	import HowFull from './HowFull.svelte';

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
			<HowFull use={u} counted={u.from_counters} {part} />
		{:else}<Said
				nothing="Nobody measures this circuit: it is disabled, or it has no interface."
			/>{/if}
	{/snippet}
</ChartPanel>
