<script lang="ts">
	/** Traffic over time at full size, by any field. */
	import Choice from '#lib/explore/Choice.svelte';
	import Choices from '#lib/explore/Choices.svelte';
	import { FIELDS, oneOf, RECORDS } from '#lib/explore/fields.ts';
	import TrafficPanel from '#lib/explore/TrafficPanel.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';

	const by = $derived(oneOf(FIELDS, focus.option('by'), 'app'));
</script>

<Choices note={by.records && RECORDS}>
	<Choice
		label="By"
		options={FIELDS}
		value={by.id}
		onchoose={(f) => focus.setOption('by', f === 'app' ? null : f)}
	/>
</Choices>
<div class="grid"><TrafficPanel {by} span={12} height={560} /></div>
