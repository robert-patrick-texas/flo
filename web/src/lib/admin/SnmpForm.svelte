<script lang="ts">
	/** Adds or changes an SNMP credential. A secret goes to the server and never comes back: an empty field keeps the stored one. */
	import { untrack } from 'svelte';
	import { api, type Schema } from '../api/client.ts';
	import Check from '../forms/Check.svelte';
	import Field from '../forms/Field.svelte';
	import Editor from './Editor.svelte';

	type Input = Schema['SnmpCredentialInput'];
	let {
		credential,
		onclose
	}: { credential?: Schema['SnmpCredential'] | undefined; onclose: () => void } = $props();
	const old = untrack(() => credential);
	let name = $state(old?.name ?? '');
	let version = $state<string>(old?.version ?? 'v3');
	let level = $state<string>(old?.level ?? 'authPriv');
	let user = $state(old?.user_name ?? '');
	let authProtocol = $state<string>(old?.auth_protocol ?? 'SHA-256');
	let privProtocol = $state<string>(old?.priv_protocol ?? 'AES');
	let auth = $state('');
	let priv = $state('');
	let community = $state('');
	let main = $state(old?.default ?? false);
	let enabled = $state(old?.enabled ?? true);
	const v3 = $derived(version === 'v3');
	const signs = $derived(v3 && level !== 'noAuthNoPriv');
	const hides = $derived(v3 && level === 'authPriv');
	const kept = old ? 'Without it the stored one stays.' : '';
	/** Only what belongs to the chosen version and level. */
	const body = $derived<Input>({
		name: name.trim(),
		version: version as Input['version'],
		default: main,
		enabled,
		...(v3 ? { user_name: user.trim(), level: level as NonNullable<Input['level']> } : {}),
		...(signs ? { auth_protocol: authProtocol as NonNullable<Input['auth_protocol']> } : {}),
		...(hides ? { priv_protocol: privProtocol as NonNullable<Input['priv_protocol']> } : {}),
		...(signs && auth ? { auth_secret: auth } : {}),
		...(hides && priv ? { priv_secret: priv } : {}),
		...(!v3 && community ? { community } : {})
	});
</script>

<Editor
	title={old ? `Change ${old.name}` : 'Add a credential'}
	said="{name} is saved."
	{onclose}
	send={(dry_run) =>
		old
			? api.PUT('/snmp-credentials/{id}', {
					params: { path: { id: old.id }, query: { revision: old.revision, dry_run } },
					body
				})
			: api.POST('/snmp-credentials', { params: { query: { dry_run } }, body })}
>
	{#snippet children(wrong)}
		<Field label="Name" required maxlength={120} bind:value={name} error={wrong.of('name')} />
		<Field
			label="Version"
			bind:value={version}
			options={[
				{ value: 'v3', name: 'SNMP v3' },
				{ value: 'v2c', name: 'SNMP v2c' }
			]}
			error={wrong.of('version')}
			help={v3 ? '' : 'v2c sends its community as plain text. Take v3 where a router can.'}
		/>
		{#if v3}
			<Field label="User" required maxlength={64} bind:value={user} error={wrong.of('user_name')} />
			<Field
				label="Protection"
				bind:value={level}
				options={[
					{ value: 'authPriv', name: 'Signed and encrypted' },
					{ value: 'authNoPriv', name: 'Signed' },
					{ value: 'noAuthNoPriv', name: 'None' }
				]}
				error={wrong.of('level')}
			/>
			{#if signs}
				<Field
					label="Signed with"
					bind:value={authProtocol}
					options={['SHA', 'SHA-256', 'SHA-512'].map((v) => ({ value: v, name: v }))}
					error={wrong.of('auth_protocol')}
				/>
				<Field
					label="Key for signing"
					type="password"
					autocomplete="new-password"
					required={!old}
					maxlength={200}
					bind:value={auth}
					error={wrong.of('auth_secret')}
					help={kept}
				/>
			{/if}
			{#if hides}
				<Field
					label="Encrypted with"
					bind:value={privProtocol}
					options={['AES', 'AES-256'].map((v) => ({ value: v, name: v }))}
					error={wrong.of('priv_protocol')}
				/>
				<Field
					label="Key for encryption"
					type="password"
					autocomplete="new-password"
					required={!old}
					maxlength={200}
					bind:value={priv}
					error={wrong.of('priv_secret')}
					help={kept}
				/>
			{/if}
		{:else}
			<Field
				label="Community"
				type="password"
				autocomplete="new-password"
				required={!old}
				maxlength={200}
				bind:value={community}
				error={wrong.of('community')}
				help={kept}
			/>
		{/if}
		<Check
			label="The default one"
			bind:checked={main}
			help="For each router that has none of its own."
		/>
		<Check label="In use" bind:checked={enabled} help="flo asks no router with a disabled one." />
	{/snippet}
</Editor>
