<script lang="ts">
	/** Insight: Relationships. Which sites, groups and organizations share traffic, and what one host talks to. */
	import Partial from '#lib/frame/Partial.svelte';
	import { useAnswer } from '#lib/ask/ask.ts';
	import { byApp } from '#lib/explore/choices.ts';
	import { oneOf } from '#lib/explore/fields.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { hasSize } from '#lib/state/terms.ts';
	import HostsView from './HostsView.svelte';
	import { KINDS } from './matrix.ts';
	import MatrixPanel from './MatrixPanel.svelte';

	const HOSTS = { id: 'hosts', name: 'Hosts' };
	const VIEWS = [...KINDS, HOSTS];
	const view = $derived(oneOf(VIEWS, focus.option('view'), 'sites').id);
	const kind = $derived(KINDS.find((k) => k.id === view));
	/** The measure goes along. The order and the colors belong to one matrix. */
	const to = $derived((id: string): string => {
		const m = focus.option('m');
		return focus.href('/insight/relationships', {
			...(m ? { m } : {}),
			...(id === 'sites' ? {} : { view: id })
		});
	});
	/** A size belongs to one conversation, so no chart can answer. */
	const sized = $derived(hasSize(focus.terms));
	const apps = useAnswer(() => (sized ? null : byApp()));
</script>

{#snippet views()}
	<nav aria-label="Views of Relationships">
		{#each VIEWS as v (v.id)}
			<a href={to(v.id)} aria-current={v.id === view ? 'page' : undefined}>{v.name}</a>
		{/each}
	</nav>
	<Partial info={apps.data?.info} />
{/snippet}

<svelte:head>
	<title>{VIEWS.find((v) => v.id === view)?.name} · Relationships · flo</title>
</svelte:head>
<main>
	{#if sized}
		<h1>Relationships</h1>
		<p class="lead">
			A size or a duration belongs to one conversation, so no matrix can show it. Take it out of the
			selection, or open <a href={focus.href('/explore/conversations')}>Conversations</a>.
		</p>
		{@render views()}
	{:else if kind}{#key kind.id}<MatrixPanel {kind} {views} />{/key}
	{:else}<HostsView {views} />{/if}
</main>

<style>
	nav {
		display: flex;
		flex-wrap: wrap;
		gap: 0 26px;
		margin-bottom: 20px;
		border-bottom: 1px solid var(--border);
	}
	nav a {
		display: grid;
		align-items: center;
		min-height: max(36px, var(--touch));
		border-bottom: 2px solid transparent;
		color: var(--ink-secondary);
		text-decoration: none;
	}
	nav a:hover {
		color: var(--ink);
	}
	nav a[aria-current] {
		border-color: var(--ink);
		color: var(--ink);
		font-weight: 600;
	}
</style>
