<script lang="ts">
	/** The chosen pair: how much goes each way, and where to go from here with the two of them. */
	import { idOf, type Grid } from '#lib/charts/series.ts';
	import { explore } from '#lib/explore/choices.ts';
	import { words, type Measure } from '#lib/format.ts';
	import { linkOf } from '#lib/links.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import type { Kind } from './matrix.ts';

	interface Props {
		kind: Kind;
		grid: Grid;
		near: readonly string[];
		far: readonly string[];
		measure: Measure;
	}
	let { kind, grid, near, far, measure }: Props = $props();
	const one = $derived([near, far].map((ids) => (ids.length === 1 ? ids[0] : undefined)));
	const keyOf = $derived((id: string | undefined) =>
		id === undefined ? undefined : [...grid.rows, ...grid.cols].find((k) => idOf(k) === id)
	);
	const ends = $derived(one.map(keyOf));
	const cell = $derived((from: string, to: string) => {
		const r = grid.rows.findIndex((k) => idOf(k) === from);
		const c = grid.cols.findIndex((k) => idOf(k) === to);
		// One that the limit cut off has no row here.
		return r < 0 || c < 0 ? undefined : grid.value[r]?.[c];
	});
	const ways = $derived.by(() => {
		const [a, b] = ends;
		if (!a || !b) return [];
		const all = [
			[a, b],
			[b, a]
		] as const;
		return (a.id === b.id ? all.slice(0, 1) : all).map(([from, to]) => ({
			from,
			to,
			value: cell(from.id, to.id)
		}));
	});
</script>

{#snippet end(k: { id: string; name: string })}
	{const href = $derived(linkOf(kind.field, k.id))}
	{#if href}<a {href}>{k.name}</a>{:else}{k.name}{/if}
{/snippet}

<section class="t-panel" aria-label="The chosen pair">
	{#if ways.length > 0}
		<dl>
			{#each ways as w (w.from.id + w.to.id)}
				<div>
					<dt>{@render end(w.from)} to {@render end(w.to)}</dt>
					<dd>{w.value === undefined ? 'cut from the table' : words(w.value, measure)}</dd>
				</div>
			{/each}
		</dl>
	{/if}
	<nav aria-label="More about the pair">
		<a class="control" href={explore()}>Explore</a>
		<a class="control" href={explore('/conversations')}>Conversations</a>
		{#if kind.field === 'site'}<a class="control" href={focus.href('/insight/path')}>Path</a>{/if}
	</nav>
</section>

<style>
	section {
		/* As wide as the panel below it, which counts in twelfths. */
		grid-column: span 12;
		padding: 12px 16px;
		border-radius: min(var(--radius-small), 8px);
	}
	dl {
		margin: 0 0 12px;
	}
	dl div {
		display: flex;
		justify-content: space-between;
		gap: 12px;
		padding: 3px 0;
	}
	dt {
		color: var(--ink-secondary);
	}
	dt a {
		color: var(--ink);
	}
	dd {
		margin: 0;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
	}
	nav {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	.control {
		text-decoration: none;
	}
</style>
