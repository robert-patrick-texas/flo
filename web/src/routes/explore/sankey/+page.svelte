<script lang="ts">
	/** Who talks to what at full size. A person chooses the columns (R-18). */
	import Choice from '#lib/explore/Choice.svelte';
	import Choices from '#lib/explore/Choices.svelte';
	import { oneOf, some } from '#lib/explore/fields.ts';
	import { levelOf } from '#lib/explore/level.ts';
	import { NETWORK } from '#lib/explore/networks.ts';
	import SankeyPanel from '#lib/explore/SankeyPanel.svelte';
	import { phone } from '#lib/explore/screen.ts';
	import { focus } from '#lib/state/focus.svelte.ts';

	const NEAR = some(
		'near.region',
		'near.site',
		'near.organization',
		'near.label',
		'near.range',
		'near.host'
	);
	const MIDDLE = some(
		'app',
		'service',
		'protocol',
		'group',
		'router',
		'interface',
		'circuit',
		'carrier',
		'dscp'
	);
	const FAR = [
		NETWORK,
		...some('far.site', 'far.organization', 'far.range', 'far.host', 'far.provider', 'far.as')
	];
	/** Until a person chooses, the level below what is selected. */
	const near = $derived(
		oneOf(NEAR, focus.option('from'), levelOf(focus.terms, 2)?.id ?? 'near.host')
	);
	const middle = $derived(oneOf(MIDDLE, focus.option('via'), 'app'));
	const far = $derived(oneOf(FAR, focus.option('to'), NETWORK.id));
</script>

<Choices note={phone.current ? 'A phone has room for the middle and the other end' : undefined}>
	<Choice
		label="Near end"
		options={NEAR}
		value={near.id}
		onchoose={(f) => focus.setOption('from', f)}
	/>
	<Choice
		label="Middle"
		options={MIDDLE}
		value={middle.id}
		onchoose={(f) => focus.setOption('via', f === 'app' ? null : f)}
	/>
	<Choice
		label="Other end"
		options={FAR}
		value={far.id}
		onchoose={(f) => focus.setOption('to', f === NETWORK.id ? null : f)}
	/>
</Choices>
<div class="grid">
	{#key `${near.id} ${middle.id} ${far.id}`}
		<SankeyPanel span={12} height={680} left={near} {middle} right={far} start={12} />
	{/key}
</div>
