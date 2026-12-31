<script lang="ts">
	/** Who talks to what at full size. A person chooses the columns (R-18). */
	import Choice from '#lib/explore/Choice.svelte';
	import Choices from '#lib/explore/Choices.svelte';
	import { serverRefused, WITH_SERVERS } from '#lib/entity/byserver.ts';
	import { oneOf } from '#lib/explore/fields.ts';
	import HubsPanel from '#lib/explore/HubsPanel.svelte';
	import { levelOf } from '#lib/explore/level.ts';
	import { NETWORK } from '#lib/explore/networks.ts';
	import OfRouters from '#lib/explore/OfRouters.svelte';
	import SankeyPanel from '#lib/explore/SankeyPanel.svelte';
	import { phone } from '#lib/explore/screen.ts';
	import { focus } from '#lib/state/focus.svelte.ts';

	const some = (...ids: string[]) =>
		ids.flatMap((id) => WITH_SERVERS.find((f) => f.id === id) ?? []);
	const NEAR = some(
		'near.region',
		'near.site',
		'near.organization',
		'near.label',
		'near.range',
		'near.host',
		'near.server'
	);
	const HUB = { id: 'data_center', name: 'Data center on the way' };
	const MIDDLE = [
		...some(
			'app',
			'service',
			'protocol',
			'group',
			'router',
			'interface',
			'circuit',
			'carrier',
			'dscp'
		),
		HUB
	];
	const FAR = [
		NETWORK,
		...some(
			'far.site',
			'far.organization',
			'far.range',
			'far.host',
			'far.server',
			'far.provider',
			'far.as'
		)
	];
	/** Until a person chooses, the level below what is selected. */
	const middle = $derived(oneOf(MIDDLE, focus.option('via'), 'app'));
	const hubs = $derived(middle.id === HUB.id);
	/** Each half is a question of its own: one end with the middle. flo counts by server beside a few fields only. */
	const goes = $derived(
		(end: { id: string }, mid: { id: string }): boolean =>
			!serverRefused({ group_by: [end.id, mid.id], selection: focus.terms })
	);
	const nears = $derived(NEAR.filter((f) => goes(f, middle)));
	const fars = $derived(FAR.filter((f) => goes(f, middle)));
	const near = $derived(
		oneOf(nears, focus.option('from'), levelOf(focus.terms, 2)?.id ?? 'near.host')
	);
	const far = $derived(oneOf(fars, focus.option('to'), NETWORK.id));
	const middles = $derived(MIDDLE.filter((f) => goes(near, f) && goes(far, f)));
</script>

<Choices
	note={phone.current && !hubs ? 'A phone has room for the middle and the other end' : undefined}
>
	{#if !hubs}
		<Choice
			label="Near end"
			options={nears}
			value={near.id}
			onchoose={(f) => focus.setOption('from', f)}
		/>
	{/if}
	<Choice
		label="Middle"
		options={middles}
		value={middle.id}
		onchoose={(f) => focus.setOption('via', f === 'app' ? null : f)}
	/>
	{#if !hubs}
		<Choice
			label="Other end"
			options={fars}
			value={far.id}
			onchoose={(f) => focus.setOption('to', f === NETWORK.id ? null : f)}
		/>
	{/if}
</Choices>
<div class="grid">
	{#if hubs}<HubsPanel />{:else}
		<OfRouters fields={[middle.id]}>
			{#key `${near.id} ${middle.id} ${far.id}`}
				<SankeyPanel span={12} height={680} left={near} {middle} right={far} start={12} />
			{/key}
		</OfRouters>
	{/if}
</div>
