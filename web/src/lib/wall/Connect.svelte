<script lang="ts">
	/** Connects a screen with its token. The browser keeps the session as long as the token lasts, also after a restart. */
	import { answer, api } from '../api/client.ts';
	import Buttons from '../forms/Buttons.svelte';
	import Door from '../forms/Door.svelte';
	import Field from '../forms/Field.svelte';
	import { Wrong } from '../forms/wrong.svelte.ts';
	import { rooted } from '../root.ts';
	import { session } from '../state/session.svelte.ts';

	const wrong = new Wrong();
	let token = $state('');
	function connect(e: SubmitEvent): void {
		e.preventDefault();
		void wrong.during(async () => {
			const made = await answer(api.POST('/session/display', { body: { token: token.trim() } }));
			token = '';
			session.signIn(made);
		});
	}
</script>

<svelte:head><title>Wall screen · flo</title></svelte:head>
<Door>
	<h1>Connect this screen</h1>
	<form onsubmit={connect}>
		<Field
			label="Token"
			type="password"
			autocomplete="off"
			required
			maxlength={200}
			bind:value={token}
			error={wrong.of('token')}
			help="An admin makes it under Admin, Tokens, for a wall screen. It opens one dashboard, and this screen keeps it until the token ends."
		/>
		<Buttons main="Connect" working="Connecting" {wrong} />
	</form>
	<p class="other"><a href={rooted('/login?to=%2Fwall')}>Sign in with your name</a></p>
</Door>

<style>
	.other {
		margin: 16px 0 0;
	}
</style>
