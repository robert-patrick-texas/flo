<script lang="ts">
	/** The help of one page, at an address of its own. */
	import { page } from '$app/state';
	import { ALL, pathOf } from '#lib/help/all.ts';
	import PageHelp from '#lib/help/PageHelp.svelte';
	import { guideHref } from '#lib/help/texts.ts';
	import { rooted } from '#lib/root.ts';

	const help = $derived(ALL.find((h) => pathOf(h) === `/${page.params['page']}`));
</script>

<svelte:head><title>Help: {help?.title ?? 'not found'} · flo</title></svelte:head>
<main>
	{#if help}
		<h1><span class="of">Help:</span> {help.title}</h1>
		<PageHelp {help} level={2} whole />
	{:else}
		<h1>No help is here</h1>
		<p class="lead">The address may be old. Look in the list of all pages.</p>
	{/if}
	<p class="links">
		<a href={rooted('/help')}>All help</a>
		{#if help}<a href={guideHref(help.guide)} target="_blank" rel="noreferrer">Guide</a>{/if}
	</p>
</main>

<style>
	main {
		max-width: calc(76ch + 2 * var(--edge));
	}
	.links {
		display: flex;
		gap: 4px 18px;
		margin: 24px 0 0;
	}
	a {
		min-height: var(--touch);
	}
</style>
