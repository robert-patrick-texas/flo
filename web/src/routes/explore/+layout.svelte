<script lang="ts">
	/** Around each view of Explore: the answer first, then the views, then what is missing. */
	import { page } from '$app/state';
	import type { Snippet } from 'svelte';
	import { useAnswer } from '#lib/ask/ask.ts';
	import { byApp, explore } from '#lib/explore/choices.ts';
	import Hero from '#lib/explore/Hero.svelte';
	import { scopeOf } from '#lib/explore/subject.ts';
	import { titleOf } from '#lib/explore/tabs.ts';
	import Tabs from '#lib/explore/Tabs.svelte';
	import Partial from '#lib/frame/Partial.svelte';
	import { hasFlows } from '#lib/frame/states.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import { hasSize } from '#lib/state/terms.ts';

	let { children }: { children: Snippet } = $props();
	const LISTS = ['/explore/conversations', '/explore/records'];
	/** A size belongs to a conversation, so no chart can answer. One message is better than one from every chart. */
	const sized = $derived(hasSize(focus.terms));
	const lost = $derived(sized && !LISTS.includes(page.url.pathname));
	const apps = useAnswer(() => (sized ? null : byApp()));
	/** Nothing ever came. A page of empty charts would not say what to do. */
	const fresh = $derived(apps.data !== undefined && !hasFlows(apps.data.info.newest));
</script>

<svelte:head><title>{titleOf(focus.terms, page.url.pathname)}</title></svelte:head>
<main>
	{#if fresh}
		<h1>No router sends flows yet</h1>
	{:else if sized}
		<h1><span class="of">{scopeOf(focus.terms)}:</span> conversations by size</h1>
		<Tabs />
	{:else}
		<Hero />
		<Tabs />
		<Partial info={apps.data?.info} />
	{/if}
	{#if fresh}
		<div class="t-panel only">
			<p>
				The charts begin with the first flow. An admin adds the routers, and tells them to send to
				flo.
			</p>
			{#if session.may('admin')}<a class="control" href="/welcome">Open Welcome</a>{/if}
		</div>
	{:else if lost}
		<div class="t-panel only">
			<p>A size or a duration belongs to one conversation, so no chart can show it.</p>
			<a class="control" href={explore('/conversations')}>Open Conversations</a>
		</div>
	{:else}
		{@render children()}
	{/if}
</main>

<style>
	h1 {
		margin-bottom: 20px;
	}
	.only {
		display: grid;
		justify-items: center;
		gap: 12px;
		padding: 64px 16px;
		border-radius: min(var(--radius-small), 8px);
	}
	p {
		margin: 0;
		color: var(--ink-secondary);
	}
	.control {
		text-decoration: none;
	}
</style>
