<script lang="ts">
	/** Any field ranked by what matters to the person: most sent, most received, or the most hosts (R-15). */
	import Choice from '#lib/explore/Choice.svelte';
	import Choices from '#lib/explore/Choices.svelte';
	import { FIELDS, oneOf } from '#lib/explore/fields.ts';
	import OfRouters from '#lib/explore/OfRouters.svelte';
	import RankPanel from '#lib/explore/RankPanel.svelte';
	import { BETWEEN } from '#lib/frame/states.ts';
	import { chart } from '#lib/ask/ask.ts';
	import { wayOf } from '#lib/explore/hosts.ts';
	import { focus } from '#lib/state/focus.svelte.ts';

	const ORDERS = [
		{ id: 'both', name: 'In and out together' },
		{ id: 'in', name: 'Most received' },
		{ id: 'out', name: 'Most sent' },
		{ id: 'hosts', name: 'Sent to the most hosts' },
		{ id: 'by-hosts', name: 'Received from the most hosts' }
	] as const;
	const by = $derived(oneOf(FIELDS, focus.option('by'), 'near.site'));
	const chosen = $derived(oneOf(ORDERS, focus.option('order'), 'both'));
	const order = $derived(chosen.id);
	const hosts = $derived(
		order === 'hosts' ? ('out' as const) : order === 'by-hosts' ? ('in' as const) : undefined
	);
	/** "Most sent" is about what was sent alone, also where the page shows both or inbound. */
	const one = $derived(order === 'in' || order === 'out' ? { order, direction: order } : {});
	const blind = $derived(
		hosts !== undefined &&
			wayOf(
				chart({ kind: 'ranking', measure: 'hosts', group_by: [by.id], direction: hosts }, by.id)
			) === 'none'
	);
	/** Without a selection each flow stands at one end. */
	const note = $derived(
		focus.empty && !hosts && by.id.startsWith('near.')
			? `${BETWEEN} Choose one to see all of its traffic`
			: undefined
	);
</script>

<Choices>
	<Choice label="Rank" options={FIELDS} value={by.id} onchoose={(f) => focus.setOption('by', f)} />
	<Choice
		label="By"
		options={ORDERS}
		value={order}
		onchoose={(o) => focus.setOption('order', o === 'both' ? null : o)}
	/>
</Choices>
<div class="grid">
	<OfRouters fields={[by.id]}>
		{#if blind}
			<p class="t-panel">
				Choose a site or a host first. Without one, a part of the hosts would be missing here.
			</p>
		{:else}{#key `${by.id} ${order}`}
				<RankPanel
					title="{by.name}: {chosen.name.toLowerCase()}"
					{note}
					field={by.id}
					name={by.name}
					span={12}
					height={600}
					steps={[10, 25, 50, 100, 250, 500]}
					start={25}
					trend={!hosts}
					{...hosts ? { of: 'hosts' as const, direction: hosts, order: hosts } : one}
				/>
			{/key}{/if}
	</OfRouters>
</div>

<style>
	p {
		grid-column: 1 / -1;
		margin: 0;
		padding: 48px 16px;
		border-radius: min(var(--radius-small), 8px);
		color: var(--ink-secondary);
		font-size: 13px;
		text-align: center;
	}
</style>
