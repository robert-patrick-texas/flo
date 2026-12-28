<script lang="ts">
	/** Around every page: who is signed in, the header, the selection where a page has one, and the messages. */
	import '#lib/charts.css';
	import '#lib/look.css';
	// The menu of every chart: each of these files adds its own entry to it.
	import '#lib/alerts/add.ts';
	import '#lib/dashboards/add.ts';
	import '#lib/explore/records.ts';
	import './investigations/add.ts';
	import { afterNavigate, goto } from '$app/navigation';
	import { page } from '$app/state';
	import { QueryClientProvider } from '@tanstack/svelte-query';
	import type { Snippet } from 'svelte';
	import { api } from '#lib/api/client.ts';
	import { newClient } from '#lib/ask/ask.ts';
	import { listen } from '#lib/ask/live.ts';
	import UntilFlows from '#lib/explore/UntilFlows.svelte';
	import Header from '#lib/frame/Header.svelte';
	import Notices from '#lib/frame/Notices.svelte';
	import Said from '#lib/frame/Said.svelte';
	import SelectionBar from '#lib/frame/SelectionBar.svelte';
	import DemoNote from '#lib/help/DemoNote.svelte';
	import { troubleOf } from '#lib/frame/states.ts';
	import { pathIn, rooted } from '#lib/root.ts';
	import { session } from '#lib/state/session.svelte.ts';

	let { children }: { children: Snippet } = $props();
	const client = newClient(() => session.leave());
	if (!session.ready) void session.start();

	const open = $derived(page.data.open === true);
	const framed = $derived(page.data.frame !== false);
	const signedIn = $derived(session.me !== null);

	$effect(() => {
		if (!session.ready || session.trouble || open) return;
		const here = pathIn(page.url.pathname) + page.url.search;
		const to = here === '/' ? '' : `to=${encodeURIComponent(here)}`;
		if (session.me?.must_change) void goto(rooted(`/login?password&${to}`), { replace: true });
		else if (!session.me) void goto(rooted('/login' + (to && `?${to}`)), { replace: true });
	});
	/** What one person saw is not shown to the next one. */
	$effect(() => {
		if (!signedIn) return client.clear();
		return listen(client);
	});
	afterNavigate(({ from, to }) => {
		// "/sites/[id]" counts as "/sites". A change of the selection is no new page.
		const route = to?.route.id?.replace(/\/\[.*$/, '');
		if (
			route &&
			session.me &&
			!session.me.display &&
			route !== from?.route.id?.replace(/\/\[.*$/, '')
		)
			void api.POST('/page-views', { body: { page: route } }).catch(() => undefined);
	});
</script>

<svelte:window onstorage={(e) => session.elsewhere(e)} />
<QueryClientProvider {client}>
	{#if session.trouble && !open}
		<main>
			<Said trouble={troubleOf(session.trouble)} height={320} again={() => void session.start()} />
		</main>
	{:else if open || (session.ready && signedIn)}
		{#if framed && signedIn}
			<a class="skip" href="#content">Go to the content</a>
			<Header />
			{#if page.data.selection}<SelectionBar />{/if}
		{/if}
		{#if signedIn}<DemoNote {framed} />{/if}
		<div id="content" tabindex="-1"><UntilFlows>{@render children()}</UntilFlows></div>
	{/if}
	<Notices />
</QueryClientProvider>

<style>
	#content:focus {
		outline: none;
	}
	.skip {
		position: absolute;
		z-index: 50;
		top: 8px;
		left: 8px;
		padding: 8px 14px;
		border-radius: 6px;
		background: var(--surface);
	}
</style>
