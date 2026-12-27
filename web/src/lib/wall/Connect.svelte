<script lang="ts">
	/** Connects a screen with its token. The browser keeps the session as long as the token lasts, also after a restart. */
	import { answer, api } from '../api/client.ts';
	import Buttons from '../forms/Buttons.svelte';
	import Field from '../forms/Field.svelte';
	import { Wrong } from '../forms/wrong.svelte.ts';
	import Mark from '../frame/Mark.svelte';
	import { session } from '../state/session.svelte.ts';

	const wrong = new Wrong();
	let token = $state('');
	function connect(e: SubmitEvent): void {
		e.preventDefault();
		void wrong.during(async () => {
			const me = await answer(api.POST('/session/display', { body: { token: token.trim() } }));
			token = '';
			session.enter(me);
		});
	}
</script>

<svelte:head><title>Wall screen · flo</title></svelte:head>
<main>
	<div class="t-panel card">
		<p class="brand"><Mark size={30} />flo</p>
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
		<p class="other"><a href="/login?to=%2Fwall">Sign in with your name</a></p>
	</div>
	<theme-menu></theme-menu>
</main>

<style>
	main {
		display: grid;
		align-content: center;
		justify-items: center;
		gap: 16px;
		min-height: 100vh;
		padding-block: 32px;
	}
	.card {
		width: min(400px, 100%);
		padding: 28px 28px 30px;
		border-radius: min(var(--radius-small), 10px);
	}
	.brand {
		display: flex;
		align-items: center;
		gap: 9px;
		margin: 0 0 22px;
		font-size: 30px;
		font-weight: 800;
		letter-spacing: -0.03em;
		line-height: 1;
	}
	h1 {
		min-height: 0;
		margin-bottom: 16px;
		font-size: 20px;
		line-height: 26px;
	}
	form {
		display: grid;
		gap: 16px;
	}
	.other {
		margin: 16px 0 0;
	}
</style>
