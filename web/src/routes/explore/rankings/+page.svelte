<script lang="ts">
	/** Any field ranked by what matters to the person: most sent, most received, or the most hosts (R-15). */
	import { offered, WITH_SERVERS } from '#lib/entity/byserver.ts';
	import Choice from '#lib/explore/Choice.svelte';
	import Choices from '#lib/explore/Choices.svelte';
	import { bothEnds, oneOf } from '#lib/explore/fields.ts';
	import OfRouters from '#lib/explore/OfRouters.svelte';
	import RankPanel from '#lib/explore/RankPanel.svelte';
	import { BETWEEN } from '#lib/frame/states.ts';
	import { focus } from '#lib/state/focus.svelte.ts';

	const ORDERS = [
		{ id: 'both', name: 'In and out together' },
		{ id: 'in', name: 'Most received' },
		{ id: 'out', name: 'Most sent' },
		{ id: 'hosts', name: 'Sent to the most hosts' },
		{ id: 'by-hosts', name: 'Received from the most hosts' }
	] as const;
	const chosen = $derived(oneOf(ORDERS, focus.option('order'), 'both'));
	const order = $derived(chosen.id);
	const hosts = $derived(
		order === 'hosts' ? ('out' as const) : order === 'by-hosts' ? ('in' as const) : undefined
	);
	const asks = $derived({
		selection: focus.terms,
		...(hosts ? { measure: 'hosts' as const } : {})
	});
	const fields = $derived(offered(WITH_SERVERS, asks));
	const by = $derived(oneOf(fields, focus.option('by'), 'near.site'));
	/** flo does not know the number of hosts by server. */
	const orders = $derived(
		by.id.endsWith('.server') ? ORDERS.filter((o) => !o.id.endsWith('hosts')) : ORDERS
	);
	/** "Most sent" is about what was sent alone, also where the page shows both or inbound. */
	const one = $derived(order === 'in' || order === 'out' ? { order, direction: order } : {});
	/** Without a selection each flow stands at one end, but in a list of hosts, sites or servers. */
	const note = $derived(
		focus.empty && !hosts && by.id.startsWith('near.') && !bothEnds([by.id]).both_ends
			? `${BETWEEN} Choose one to see all of its traffic`
			: undefined
	);
</script>

<Choices>
	<Choice label="Rank" options={fields} value={by.id} onchoose={(f) => focus.setOption('by', f)} />
	<Choice
		label="By"
		options={orders}
		value={order}
		onchoose={(o) => focus.setOption('order', o === 'both' ? null : o)}
	/>
</Choices>
<div class="grid">
	<OfRouters fields={[by.id]}>
		{#key `${by.id} ${order}`}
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
		{/key}
	</OfRouters>
</div>
