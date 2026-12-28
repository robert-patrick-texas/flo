<script lang="ts">
	/** Who may see a wall: a screen with its token, and everybody who is signed in. It heals by itself. */
	import type { Snippet } from 'svelte';
	import { updated } from '$app/state';
	import { useQueryClient } from '@tanstack/svelte-query';
	import { keepAwake } from '#lib/awake.ts';
	import Said from '#lib/frame/Said.svelte';
	import { troubleOf } from '#lib/frame/states.ts';
	import { rooted } from '#lib/root.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Connect from '#lib/wall/Connect.svelte';

	let { children }: { children: Snippet } = $props();
	const AGAIN = 30_000;
	const RELEASE = 10 * 60_000;
	const client = useQueryClient();

	/** Nobody is there to press "Try again". */
	function again(): void {
		if (session.trouble) return void session.start();
		void client.refetchQueries({ type: 'active', predicate: (q) => q.state.status === 'error' });
	}
	/** A screen stays open for months. After an update of flo it takes the new pages. */
	async function renew(): Promise<void> {
		// While flo restarts there is no answer. The next time there is.
		if (await updated.check().catch(() => false)) location.reload();
	}
	$effect(() => {
		const timers = [setInterval(again, AGAIN), setInterval(() => void renew(), RELEASE)];
		return () => timers.forEach(clearInterval);
	});
	/** Also while flo restarts. A screen where nobody has signed in may sleep. */
	const on = $derived(Boolean(session.me ?? session.trouble));
	$effect(() => (on ? keepAwake() : undefined));
</script>

{#if session.trouble}
	<Said trouble={troubleOf(session.trouble)} height={480} />
{:else if session.me?.must_change}
	<Said
		trouble={{ refused: true, title: 'Your password must be changed first.', next: '' }}
		height={320}
	/>
	<p><a href={rooted('/login?password&to=%2Fwall')}>Change it</a></p>
{:else if session.me}{@render children()}
{:else if session.ready}<Connect />{/if}

<style>
	p {
		text-align: center;
	}
</style>
