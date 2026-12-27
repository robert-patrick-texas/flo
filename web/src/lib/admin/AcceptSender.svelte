<script lang="ts">
	/** Registers an address that already sends. Its flows count from now on: what was dropped cannot come back. */
	import { untrack } from 'svelte';
	import { api, type Schema } from '../api/client.ts';
	import Field from '../forms/Field.svelte';
	import Editor from './Editor.svelte';
	import { choices, siteName, useSites } from './lists.ts';
	import { POSITIONS } from './words.ts';

	let { sender, onclose }: { sender: Schema['Sender']; onclose: () => void } = $props();
	const sites = useSites();
	let name = $state(untrack(() => sender.propose?.name ?? ''));
	let site = $state('');
	let position = $state('');
</script>

<Editor
	title="Accept {sender.address}"
	plain
	main="Accept"
	said="{name} is registered. Its flows count from now on."
	{onclose}
	send={() =>
		api.POST('/senders/accept', {
			body: {
				address: sender.address,
				name: name.trim(),
				site_id: Number(site),
				...(position ? { position } : {})
			}
		})}
>
	{#snippet children(wrong)}
		<Field label="Name" required maxlength={120} bind:value={name} error={wrong.of('name')} />
		<Field
			label="Site"
			required
			bind:value={site}
			options={choices(sites.data, siteName, 'Choose a site')}
			error={wrong.of('site_id')}
			help="Every report by site needs it."
		/>
		<Field
			label="Position"
			bind:value={position}
			options={POSITIONS}
			error={wrong.of('position')}
			help="Where it stands in the network. It helps to suggest the roles of its interfaces."
		/>
		<p>An address is no proof: let a firewall rule say who may send to flo.</p>
	{/snippet}
</Editor>

<style>
	p {
		margin: 0;
		color: var(--ink-secondary);
	}
</style>
