<script lang="ts">
	/** Traffic over time at full size, by any field. */
	import { offered, STACKED } from '#lib/entity/byserver.ts';
	import Choice from '#lib/explore/Choice.svelte';
	import Choices from '#lib/explore/Choices.svelte';
	import { oneOf } from '#lib/explore/fields.ts';
	import OfRouters from '#lib/explore/OfRouters.svelte';
	import TrafficPanel from '#lib/explore/TrafficPanel.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';

	const fields = $derived(offered(STACKED, { selection: focus.terms }));
	const by = $derived(oneOf(fields, focus.option('by'), 'app'));
</script>

<Choices>
	<Choice
		label="By"
		options={fields}
		value={by.id}
		onchoose={(f) => focus.setOption('by', f === 'app' ? null : f)}
	/>
</Choices>
<div class="grid">
	<OfRouters fields={[by.id]}><TrafficPanel {by} span={12} height={560} /></OfRouters>
</div>
