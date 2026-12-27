<script lang="ts">
	/** Adds or changes an account. A new one gets its password in the next step. */
	import { untrack } from 'svelte';
	import { api, type Schema } from '../api/client.ts';
	import Check from '../forms/Check.svelte';
	import Field from '../forms/Field.svelte';
	import Editor from './Editor.svelte';
	import { ACCOUNT_ROLES } from './accounts.ts';

	interface Props {
		account?: Schema['Account'] | undefined;
		onclose: () => void;
		onadded?: (made: Schema['Account']) => void;
	}
	let { account, onclose, onadded }: Props = $props();
	const old = untrack(() => account);
	let signIn = $state(old?.sign_in ?? '');
	let name = $state(old?.name ?? '');
	let role = $state<string>(old?.role ?? 'read-only');
	let enabled = $state(old?.enabled ?? true);
	const body = $derived({
		sign_in: signIn.trim(),
		name: name.trim(),
		role: role as Schema['AccountRole'],
		enabled
	});
</script>

<Editor
	title={old ? `Change ${old.name}` : 'Add a user'}
	plain
	main={old ? 'Save' : 'Next: the password'}
	said={old ? `${name} is saved.` : `${name} is added. Now give a password.`}
	{onclose}
	onsaved={(made) => !old && onadded?.(made as Schema['Account'])}
	send={() =>
		old
			? api.PUT('/accounts/{id}', {
					params: { path: { id: old.id }, query: { revision: old.revision } },
					body
				})
			: api.POST('/accounts', { body })}
>
	{#snippet children(wrong)}
		<Field label="Name" required maxlength={120} bind:value={name} error={wrong.of('name')} />
		<Field
			label="Sign-in name"
			required
			maxlength={64}
			autocomplete="off"
			autocapitalize="none"
			bind:value={signIn}
			error={wrong.of('sign_in')}
			help="Small letters, digits, dots and dashes."
		/>
		<Field label="Role" bind:value={role} options={ACCOUNT_ROLES} error={wrong.of('role')} />
		{#if old}<Check
				label="May sign in"
				bind:checked={enabled}
				help="Without it the open sessions end at once."
			/>
			{#if old.tokens > 0}<p>
					◆ This person made {old.tokens === 1
						? 'a token that works'
						: `${old.tokens} tokens that work`} on without the account. End {old.tokens === 1
						? 'it'
						: 'them'} under Tokens.
				</p>{/if}
		{/if}
	{/snippet}
</Editor>

<style>
	p {
		margin: 0;
		color: var(--ink-attention);
	}
</style>
