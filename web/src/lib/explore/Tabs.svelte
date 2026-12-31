<script lang="ts">
	/** The views of Explore. The selection and the measure go along. */
	import { page } from '$app/state';
	import { pathIn } from '../root.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { explore, measure, MEASURES } from './choices.ts';
	import Choice from './Choice.svelte';
	import { tabsFor, viewOf } from './tabs.ts';

	const at = $derived(viewOf(pathIn(page.url.pathname)));
	const tabs = $derived(tabsFor(focus.terms, at));
	/** The lists have amounts of their own, in bytes. */
	const lists = ['/talkers', '/conversations', '/records', '/line'];
	/** A ranking by a number of hosts has a measure already. */
	const hosts = $derived(at === '/rankings' && (focus.option('order') ?? '').endsWith('hosts'));
	const measured = $derived(!lists.includes(at) && !hosts);

	let nav: HTMLElement;
	/** On a phone the row is longer than the screen. The open view, with a part of the next one, is in it. */
	$effect(() => {
		void at;
		const tab = nav.querySelector<HTMLElement>('[aria-current]');
		if (tab) nav.scrollLeft = tab.offsetLeft - (nav.clientWidth - tab.offsetWidth) / 2;
	});
</script>

<div class="row">
	<nav aria-label="Views of Explore" bind:this={nav}>
		{#each tabs as [path, name] (path)}
			<a href={explore(path)} aria-current={at === path ? 'page' : undefined}>{name}</a>
		{/each}
	</nav>
	{#if measured}
		<Choice
			label="Show"
			options={MEASURES}
			value={measure()}
			onchoose={(m) => focus.setOption('m', m === 'bits_per_second' ? null : m)}
		/>
	{/if}
</div>

<style>
	.row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 8px 16px;
		min-height: 40px;
		margin-bottom: 16px;
		border-bottom: 1px solid var(--border);
	}
	nav {
		position: relative;
		display: flex;
		align-self: end;
		gap: 0 26px;
		min-width: 0;
		overflow-x: auto;
		scrollbar-width: none;
	}
	a {
		display: grid;
		align-items: center;
		min-height: max(34px, var(--touch));
		padding: 2px 1px 0;
		border-bottom: 2px solid transparent;
		color: var(--ink-secondary);
		font-size: 14px;
		text-decoration: none;
		white-space: nowrap;
	}
	a:hover {
		color: var(--ink);
	}
	a:focus-visible {
		outline-offset: -2px;
	}
	a[aria-current] {
		border-color: var(--ink);
		color: var(--ink);
		font-weight: 600;
	}
	@media (max-width: 1280px) {
		nav {
			gap: 0 18px;
		}
	}
	@media (max-width: 760px) {
		.row {
			flex-direction: column-reverse;
			align-items: stretch;
		}
		nav {
			align-self: stretch;
		}
	}
</style>
