<script lang="ts">
	/** Sets the password of someone else. An account without one cannot sign in. */
	import { api, type Schema } from '../api/client.ts';
	import Check from '../forms/Check.svelte';
	import Field from '../forms/Field.svelte';
	import Editor from './Editor.svelte';

	let { account, onclose }: { account: Schema['Account']; onclose: () => void } = $props();
	const LEAST = 15;
	let password = $state('');
	let change = $state(true);
	const short = $derived(password !== '' && password.length < LEAST);
</script>

<Editor
	title="Set the password of {account.name}"
	plain
	main="Set the password"
	said="{account.name} has a new password."
	{onclose}
	stop={password.length < LEAST}
	send={() =>
		api.PUT('/accounts/{id}/password', {
			params: { path: { id: account.id } },
			body: { password, must_change: change }
		})}
>
	{#snippet children(wrong)}
		<Field
			label="New password"
			type="password"
			autocomplete="new-password"
			required
			maxlength={256}
			bind:value={password}
			error={short ? `Give at least ${LEAST} characters.` : wrong.of('password')}
			help="At least {LEAST} characters. The open sessions of this person end."
		/>
		<Check label="Ask for another one at the next sign-in" bind:checked={change} />
	{/snippet}
</Editor>
