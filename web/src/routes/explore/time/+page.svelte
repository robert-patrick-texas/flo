<script lang="ts">
	/** Traffic over time at full size, by any field. */
	import Choice from '#lib/explore/Choice.svelte';
	import Choices from '#lib/explore/Choices.svelte';
	import { oneOf, STACKED } from '#lib/explore/fields.ts';
	import OfRouters from '#lib/explore/OfRouters.svelte';
	import TrafficPanel from '#lib/explore/TrafficPanel.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';

	const by = $derived(oneOf(STACKED, focus.option('by'), 'app'));
</script>

<Choices>
	<Choice
		label="By"
		options={STACKED}
		value={by.id}
		onchoose={(f) => focus.setOption('by', f === 'app' ? null : f)}
	/>
</Choices>
<div class="grid">
	<OfRouters fields={[by.id]}><TrafficPanel {by} span={12} height={560} /></OfRouters>
</div>
