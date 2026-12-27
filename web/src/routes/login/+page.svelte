<script lang="ts">
	/** Signing in, and changing a password: at the first time, or by choice from the account menu. */
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { answer, api } from '#lib/api/client.ts';
	import Buttons from '#lib/forms/Buttons.svelte';
	import Door from '#lib/forms/Door.svelte';
	import Field from '#lib/forms/Field.svelte';
	import { Wrong } from '#lib/forms/wrong.svelte.ts';
	import { inside } from '#lib/inside.ts';
	import { notices } from '#lib/state/notices.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';

	const LEAST = 15;
	const wrong = new Wrong();
	let name = $state('');
	let password = $state('');
	let next = $state('');
	let again = $state('');
	let differ = $state(false);
	const change = $derived(
		session.me !== null && (session.me.must_change || page.url.searchParams.has('password'))
	);
	const go = (): Promise<void> => goto(inside(page.url.searchParams.get('to')), { replace: true });
	$effect(() => {
		if (session.me && !change) void go();
	});

	function signIn(e: SubmitEvent): void {
		e.preventDefault();
		void wrong.during(async () => {
			session.enter(await answer(api.POST('/session', { body: { sign_in: name, password } })));
			// The next form asks for it again: whoever changes a password must know it.
			password = '';
		});
	}
	async function setPassword(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		differ = next !== again;
		if (differ) return;
		const done = await wrong.during(async () => {
			await answer(api.PUT('/session/password', { body: { old: password, new: next } }));
			await session.start();
		});
		if (!done) return;
		notices.say('Your password is changed. Your other sessions have ended.');
		await go();
	}
</script>

<svelte:head><title>{change ? 'Change password' : 'Sign in'} · flo</title></svelte:head>
<Door>
	{#if change}
		<h1>Change your password</h1>
		{#if session.me?.must_change}<p>Choose your own password before you go on.</p>{/if}
		<form onsubmit={setPassword}>
			<Field
				label="Password now"
				type="password"
				autocomplete="current-password"
				required
				maxlength={256}
				bind:value={password}
				error={wrong.of('old')}
			/>
			<Field
				label="New password"
				type="password"
				autocomplete="new-password"
				required
				minlength={LEAST}
				maxlength={256}
				help="{LEAST} characters or more. A few words that only you would put together are good."
				bind:value={next}
				error={wrong.of('new')}
			/>
			<Field
				label="New password again"
				type="password"
				autocomplete="new-password"
				required
				maxlength={256}
				bind:value={again}
				error={differ ? 'The two are not the same.' : undefined}
			/>
			<Buttons
				main="Change password"
				{wrong}
				{...session.me?.must_change ? {} : { oncancel: () => void go() }}
			/>
		</form>
	{:else}
		<h1>Sign in</h1>
		<form onsubmit={signIn}>
			<Field
				label="Name"
				autocomplete="username"
				autocapitalize="off"
				spellcheck="false"
				required
				maxlength={64}
				bind:value={name}
				error={wrong.of('sign_in')}
			/>
			<Field
				label="Password"
				type="password"
				autocomplete="current-password"
				required
				maxlength={256}
				bind:value={password}
				error={wrong.of('password')}
			/>
			<Buttons main="Sign in" working="Signing in" {wrong} />
		</form>
	{/if}
</Door>
