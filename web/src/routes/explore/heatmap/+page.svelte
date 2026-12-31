<script lang="ts">
	/** Two fields against each other at full size, and the hours of the week. */
	import Choice from '#lib/explore/Choice.svelte';
	import Choices from '#lib/explore/Choices.svelte';
	import CrossPanel from '#lib/explore/CrossPanel.svelte';
	import { explore } from '#lib/explore/choices.ts';
	import ColorChoice from '#lib/explore/ColorChoice.svelte';
	import { offered, WITH_SERVERS } from '#lib/entity/byserver.ts';
	import { HOUR, oneOf } from '#lib/explore/fields.ts';
	import { NETWORK } from '#lib/explore/networks.ts';
	import NetworksPanel from '#lib/explore/NetworksPanel.svelte';
	import OfRouters from '#lib/explore/OfRouters.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';

	/** Without a choice: networks by application. */
	const chosen = $derived(focus.option('rows') !== null);
	const beside = $derived((id?: string) => ({
		selection: focus.terms,
		group_by: id ? [id] : []
	}));
	const rows = $derived(oneOf(offered(WITH_SERVERS, beside()), focus.option('rows'), 'near.site'));
	const COLS = $derived(offered([HOUR, ...WITH_SERVERS], beside(rows.id)));
	const cols = $derived(oneOf(COLS, focus.option('cols'), 'app'));
	const ROWS = $derived([NETWORK, ...offered(WITH_SERVERS, beside(chosen ? cols.id : undefined))]);
</script>

<Choices>
	<Choice
		label="Rows"
		options={ROWS}
		value={chosen ? rows.id : NETWORK.id}
		onchoose={(f) => focus.setOption('rows', f === NETWORK.id ? null : f)}
	/>
	{#if chosen}
		<Choice
			label="Columns"
			options={COLS}
			value={cols.id}
			onchoose={(f) => focus.setOption('cols', f)}
		/>
		<a href={explore('/heatmap')}>Networks by application</a>
	{:else}
		<a href={explore('/heatmap', { rows: 'near.site', cols: HOUR.id })}>Sites by hour of the day</a>
	{/if}
	<ColorChoice />
</Choices>
<div class="grid">
	{#if chosen}<OfRouters fields={[rows.id, cols.id]}>
			<CrossPanel {rows} {cols} />
		</OfRouters>{:else}<NetworksPanel span={12} />{/if}
	<CrossPanel
		title="By hour and weekday"
		rows={{ id: 'weekday', name: 'Weekday' }}
		cols={{ id: 'hour', name: 'Hour' }}
		dense
	/>
</div>
