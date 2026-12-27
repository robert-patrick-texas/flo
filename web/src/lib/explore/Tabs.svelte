<script lang="ts">
	/** The views of Explore. The selection and the measure go along. */
	import { page } from '$app/state';
	import { focus } from '../state/focus.svelte.ts';
	import { explore, measure, MEASURES } from './choices.ts';
	import Choice from './Choice.svelte';
	import { subjectOf } from './subject.ts';

	const TABS = [
		['', 'Overview'],
		['/conversations', 'Conversations'],
		['/compare', 'Compare'],
		['/time', 'Over time'],
		['/map', 'Map'],
		['/sankey', 'Sankey'],
		['/heatmap', 'Heatmap'],
		['/shares', 'Shares'],
		['/rankings', 'Rankings'],
		['/records', 'Flow records']
	] as const;
	const at = $derived(page.url.pathname.replace(/^\/explore\/?/, '/').replace(/^\/$/, ''));
	/** The view of what is chosen stands beside the overview, only while there is such a thing. */
	const own = $derived.by((): [string, string] | null => {
		const { kind } = subjectOf(focus.terms);
		if (kind === 'pair') return ['/address', 'These two'];
		if (kind === 'address' || at === '/address') return ['/address', 'This address'];
		return kind !== 'none' || at === '/line' ? ['/line', 'This line'] : null;
	});
	const tabs = $derived(own ? [TABS[0], own, ...TABS.slice(1)] : TABS);
	/** The lists have amounts of their own, in bytes. */
	const measured = $derived(!['/conversations', '/records', '/line'].includes(at));
</script>

<div class="row">
	<nav aria-label="Views of Explore">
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
			flex-wrap: wrap;
		}
	}
</style>
