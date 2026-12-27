<script lang="ts">
	/** Makes a token for a program or a wall screen. */
	import { api, type Schema } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import Field from '../forms/Field.svelte';
	import { ACCOUNT_ROLES } from './accounts.ts';
	import Editor from './Editor.svelte';
	import { choices } from './lists.ts';

	let { onclose, onmade }: { onclose: () => void; onmade: (made: Schema['NewToken']) => void } =
		$props();
	let kind = $state<string>('service');
	let name = $state('');
	let role = $state<string>('read-only');
	let dashboard = $state('');
	const wall = $derived(kind === 'display');
	/** docs/design/operations.md: the token of a wall screen ends after 30 days, if nobody says more. */
	let days = $derived(wall ? '30' : '90');
	const dashboards = useGet(
		() => ['dashboards', 'choices'],
		(signal) =>
			api.GET('/dashboards', { params: { query: { of: 'shared', limit: 1000 } }, signal }),
		() => wall
	);
</script>

<Editor
	title="Make a token"
	plain
	main="Make the token"
	said="{name} is made."
	{onclose}
	onsaved={(made) => onmade(made as Schema['NewToken'])}
	stop={wall && dashboard === ''}
	send={() =>
		api.POST('/tokens', {
			body: {
				kind: kind as Schema['TokenInput']['kind'],
				name: name.trim(),
				role: wall ? 'read-only' : (role as Schema['AccountRole']),
				days: Number(days),
				...(wall ? { dashboard_id: Number(dashboard) } : {})
			}
		})}
>
	{#snippet children(wrong)}
		<Field
			label="For"
			bind:value={kind}
			options={[
				{ value: 'service', name: 'A program' },
				{ value: 'display', name: 'A wall screen' }
			]}
			error={wrong.of('kind')}
			help={wall
				? 'It opens one dashboard. Whoever has the token can also read what a read-only account reads.'
				: ''}
		/>
		<Field
			label="Name"
			required
			maxlength={120}
			bind:value={name}
			error={wrong.of('name')}
			help="Where it is used."
		/>
		{#if wall}<Field
				label="Dashboard"
				required
				bind:value={dashboard}
				options={choices(dashboards.data, (d) => d.name, 'Choose a dashboard')}
				error={wrong.of('dashboard_id')}
			/>
		{:else}<Field
				label="Role"
				bind:value={role}
				options={ACCOUNT_ROLES}
				error={wrong.of('role')}
				help="Give no more than the program needs."
			/>{/if}
		<Field
			label="Ends after"
			bind:value={days}
			options={[
				{ value: '30', name: '30 days' },
				{ value: '90', name: '90 days' },
				{ value: '180', name: '180 days' },
				{ value: '365', name: 'A year' }
			]}
			error={wrong.of('days')}
		/>
	{/snippet}
</Editor>
