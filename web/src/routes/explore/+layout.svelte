<script module lang="ts">
	/** Once for each visit: a person can choose the two days again. */
	let looked = false;
</script>

<script lang="ts">
	/** Around each view of Explore: the answer first, then the views, then what is missing. */
	import { page } from '$app/state';
	import type { Snippet } from 'svelte';
	import { useAnswer } from '#lib/ask/ask.ts';
	import { byApp, explore, isNew } from '#lib/explore/choices.ts';
	import Hero from '#lib/explore/Hero.svelte';
	import { scopeOf } from '#lib/explore/subject.ts';
	import { titleOf } from '#lib/explore/tabs.ts';
	import Tabs from '#lib/explore/Tabs.svelte';
	import Partial from '#lib/frame/Partial.svelte';
	import { pathIn } from '#lib/root.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { hasSize, sameTime, USUAL } from '#lib/state/terms.ts';

	let { children }: { children: Snippet } = $props();
	const LISTS = ['/explore/conversations', '/explore/records'];
	/** A size belongs to a conversation, so no chart can answer. One message is better than one from every chart. */
	const sized = $derived(hasSize(focus.terms));
	const lost = $derived(sized && !LISTS.includes(pathIn(page.url.pathname)));
	const apps = useAnswer(() => (sized ? null : byApp()));
	/** A flo that has just begun: its first minutes would be a dot at the end of two days. */
	$effect(() => {
		if (looked || !apps.data || apps.data.info.coverage.status === 'none') return;
		looked = true;
		if (sameTime(focus.time, USUAL) && isNew(apps.data)) focus.set({ whole: { last: '1h' } }, true);
	});
</script>

<svelte:head><title>{titleOf(focus.terms, pathIn(page.url.pathname))}</title></svelte:head>
<main>
	{#if sized}
		<h1><span class="of">{scopeOf(focus.terms)}:</span> conversations by size</h1>
		<Tabs />
	{:else}
		<Hero />
		<Tabs />
		<Partial info={apps.data?.info} />
	{/if}
	{#if lost}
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
