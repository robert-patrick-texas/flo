<script lang="ts">
	/** Gives a host a name, or changes a given one. */
	import { untrack } from 'svelte';
	import { api, type Schema } from '#lib/api/client.ts';
	import Editor from '#lib/admin/Editor.svelte';
	import Field from '#lib/forms/Field.svelte';

	/** `of` is a row of the list. A looked-up name stays as it is: its address gets a given one, which wins. */
	let { of, onclose }: { of?: Schema['HostName'] | undefined; onclose: () => void } = $props();
	const row = untrack(() => of);
	const old = row?.given ? row : undefined;
	let address = $state(row?.address ?? '');
	let name = $state(old?.name ?? '');
</script>

<Editor
	title={old ? `Change ${old.name}` : row ? `Give ${row.address} a name` : 'Add a name'}
	said="The name of {address.trim()} is saved."
	{onclose}
	send={(dry_run) => {
		const body = { address: address.trim(), name: name.trim() };
		return old
			? api.PUT('/host-names/{id}', {
					params: { path: { id: old.id }, query: { revision: old.revision ?? 0, dry_run } },
					body
				})
			: api.POST('/host-names', { params: { query: { dry_run } }, body });
	}}
>
	{#snippet children(wrong)}
		<Field
			label="Address"
			required
			readonly={!!row && !old}
			maxlength={45}
			bind:value={address}
			error={wrong.of('address')}
			help="One address, also one outside. flo asks no name server about it."
		/>
		<Field
			label="Name"
			required
			maxlength={253}
			bind:value={name}
			error={wrong.of('name')}
			help={row && !old
				? `A name server says ${row.name}. Your name wins.`
				: 'Such as s01-ph-073.example.com. flo keeps it in small letters.'}
		/>
	{/snippet}
</Editor>
