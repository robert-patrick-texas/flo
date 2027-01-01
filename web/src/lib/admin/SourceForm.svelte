<script lang="ts">
	/** Adds or changes a source of addresses, routers or names. Its secret is only ever written. */
	import { untrack } from 'svelte';
	import { api, type Schema } from '../api/client.ts';
	import Check from '../forms/Check.svelte';
	import Field from '../forms/Field.svelte';
	import Editor from './Editor.svelte';
	import { fieldsOf, LISTS, optionsOf, SOURCES } from './sources.ts';
	import { pairs } from './words.ts';

	let { source, onclose }: { source?: Schema['Source'] | undefined; onclose: () => void } =
		$props();
	const old = untrack(() => source);
	let kind = $state<string>(old?.kind ?? 'infoblox');
	let name = $state(old?.name ?? '');
	let address = $state(old?.address ?? '');
	let user = $state(old?.user ?? '');
	let secret = $state('');
	let every = $state(String(old?.every_minutes ?? 60));
	const options = $state(fieldsOf(old?.options));
	let enabled = $state(old?.enabled ?? true);
	const about = $derived(SOURCES.find((s) => s.value === kind));
	const bad = $derived(kind === 'infoblox' ? pairs(options.fields).bad : null);
	const EVERY = [
		{ value: '15', name: '15 minutes' },
		{ value: '60', name: 'Hour' },
		{ value: '360', name: '6 hours' },
		{ value: '1440', name: 'Day' },
		{ value: '10080', name: 'Week' }
	];
	const often = $derived(
		EVERY.some((e) => e.value === every)
			? EVERY
			: [...EVERY, { value: every, name: `${every} minutes` }]
	);
</script>

<Editor
	title={old ? `Change ${old.name}` : 'Add a source'}
	plain
	said="{name} is saved."
	{onclose}
	stop={bad !== null}
	send={() => {
		const body: Schema['SourceInput'] = {
			kind: kind as Schema['SourceInput']['kind'],
			name: name.trim(),
			address: address.trim(),
			every_minutes: Number(every),
			enabled,
			options: optionsOf(kind, options, old?.options),
			...(user.trim() ? { user: user.trim() } : {}),
			...(secret ? { secret } : {})
		};
		return old
			? api.PUT('/sources/{id}', {
					params: { path: { id: old.id }, query: { revision: old.revision } },
					body
				})
			: api.POST('/sources', { body });
	}}
>
	{#snippet children(wrong)}
		<Field
			label="Kind"
			bind:value={kind}
			options={SOURCES}
			disabled={old !== undefined}
			error={wrong.of('kind')}
			help={about?.help}
		/>
		<Field label="Name" required maxlength={120} bind:value={name} error={wrong.of('name')} />
		<Field
			label="Address"
			maxlength={500}
			bind:value={address}
			error={wrong.of('address')}
			help="A URL, or the path of a file on this server."
		/>
		<Field
			label="User"
			maxlength={120}
			autocomplete="off"
			bind:value={user}
			error={wrong.of('user')}
		/>
		<Field
			label="Password or token"
			type="password"
			autocomplete="new-password"
			maxlength={4000}
			bind:value={secret}
			error={wrong.of('secret')}
			help="{old?.has_secret
				? 'One is stored. Without a new one it stays. '
				: ''}Use an account that can only read."
		/>
		<Field
			label="Read it every"
			bind:value={every}
			options={often}
			error={wrong.of('every_minutes')}
		/>
		{#if kind === 'infoblox'}
			<Field
				label="Network view"
				maxlength={120}
				bind:value={options.view}
				error={wrong.of('options.view')}
				help="Without it flo reads the view default."
			/>
			<Field
				label="Which attribute holds what"
				rows={3}
				bind:value={options.fields}
				error={bad === null
					? wrong.of('options.fields')
					: `Line ${bad} is not a field, = and an attribute.`}
				help="One on each line, such as site=Site code. The fields are site, scope, class, organization, function and tag. A tag has a name too, such as tag:vlan=VLAN. Without any line, the attribute Site holds the site."
			/>
		{:else if kind === 'provider'}
			<Field
				label="List"
				required
				bind:value={options.list}
				options={LISTS}
				error={wrong.of('options.list')}
				help="Without an address flo reads it where the provider publishes it. Microsoft Azure and a plain list need one."
			/>
		{/if}
		<Check
			label="In use"
			bind:checked={enabled}
			help="A disabled source is not read any more. What it said last stays in use."
		/>
	{/snippet}
</Editor>
