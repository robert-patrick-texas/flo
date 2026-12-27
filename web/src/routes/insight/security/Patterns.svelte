<script lang="ts">
	/** What everyone sees: hosts that behave unusually, new destinations, rare ports, and the hours of the week. */
	import type { Schema } from '#lib/api/client.ts';
	import { api } from '#lib/api/client.ts';
	import { useGet, type Asked } from '#lib/ask/ask.ts';
	import CrossPanel from '#lib/explore/CrossPanel.svelte';
	import FanOut from './FanOut.svelte';
	import NewContacts from './NewContacts.svelte';
	import Notes from './Notes.svelte';
	import Ports from './Ports.svelte';

	let { body, hosts }: { body: Schema['Focus']; hosts: Asked<Schema['FanOuts']> } = $props();
	// The key is a text on purpose: an answer about days of records is not asked again each minute (ask/live.ts).
	const key = $derived(JSON.stringify(body));
	const bytes = useGet(
		() => ['security', 'bytes', key],
		(signal) => api.POST('/security/fan-out', { body: { ...body, order: 'bytes' }, signal })
	);
	const fresh = useGet(
		() => ['security', 'new', key],
		(signal) => api.POST('/security/new-destinations', { body, signal })
	);
	const ports = useGet(
		() => ['security', 'ports', key],
		(signal) => api.POST('/security/rare-ports', { body, signal })
	);
</script>

<Notes infos={[hosts, bytes, fresh, ports].map((a) => a.data?.info)} />
<div class="grid">
	<FanOut {hosts} {bytes} {body} />
	<NewContacts ask={fresh} pin={{ source: 'listNewDestinations', ask: () => ({ ...body }) }} />
	<Ports ask={ports} pin={{ source: 'listRarePorts', ask: () => ({ ...body }) }} />
	<div class="hours">
		<CrossPanel
			title="By hour and weekday"
			rows={{ id: 'weekday', name: 'Weekday' }}
			cols={{ id: 'hour', name: 'Hour' }}
			dense
		/>
	</div>
</div>

<style>
	.hours {
		display: grid;
		grid-column: span 5;
		grid-template-columns: repeat(12, minmax(0, 1fr));
		align-content: start;
		min-width: 0;
	}
	@media (max-width: 1080px) {
		.hours {
			grid-column: span 12;
		}
	}
</style>
