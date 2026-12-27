<script lang="ts">
	/** The chosen pair: how much goes each way, and where to go from here with the two of them. */
	import { chart, useAnswer } from '#lib/ask/ask.ts';
	import { UNSEEN } from '#lib/charts/known.ts';
	import type { Grid } from '#lib/charts/series.ts';
	import { explore } from '#lib/explore/choices.ts';
	import { isRate, sum, whole, words, type Measure } from '#lib/format.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { cellsOf, isOther, isOwn, keyIn, type Kind } from './matrix.ts';
	import Name from './Name.svelte';

	interface Props {
		kind: Kind;
		grid: Grid;
		near: readonly string[];
		far: readonly string[];
		measure: Measure;
	}
	let { kind, grid, near, far, measure }: Props = $props();
	const ends = $derived(
		[near, far].map((ids) => (ids.length === 1 ? keyIn(grid, ids[0]) : undefined))
	);
	const cell = $derived(cellsOf(grid));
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
			value: cell(from.id, to.id),
			shown: grid.rows.includes(from) && grid.cols.some((k) => k.id === to.id)
		}));
	});
	/** The charts below ask with one of the two at each end, and that can be other traffic than the two cells have. */
	const below = useAnswer(() => chart({ kind: 'total', measure, direction: 'both' }));
	/** A rate of a site that was silent for a time is over the other minutes, so it does not compare with that in the table. */
	const total = $derived(
		below.data &&
			!below.isPlaceholderData &&
			(!isRate(measure) || below.data.info.coverage.status === 'complete')
			? whole(below.data.total, measure)
			: null
	);
	const pair = $derived(sum(ways.map((w) => w.value ?? null)));
	const PARTS: Record<string, string> = {
		organization: 'They count the parts of an organization with it.',
		group: 'They count traffic in each group that it fits, and the table in the first one.'
	};
	const why = $derived(
		(total ?? 0) < (pair ?? 0)
			? focus.terms.some((t) => !isOwn(kind, t))
				? 'The rest of the selection fixes which of the two is near, so they miss a part.'
				: ''
			: (PARTS[kind.field] ?? '')
	);
</script>

<section class="t-panel" aria-label="The chosen pair">
	{#if ways.length > 0}
		<dl>
			{#each ways as w (w.from.id + w.to.id)}
				<div>
					<dt><Name of={w.from} field={kind.field} /> to <Name of={w.to} field={kind.field} /></dt>
					<dd>
						{!w.shown
							? `not among the ${kind.many} shown`
							: w.value === undefined
								? UNSEEN
								: words(w.value, measure)}
					</dd>
				</div>
			{/each}
		</dl>
	{/if}
	{#if ways.length > 0 && isOther(total, pair)}
		<p>
			The charts below have {words(total, measure)}. {why}
		</p>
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
	dt :global(a) {
		color: var(--ink);
	}
	p {
		margin: 0 0 12px;
		color: var(--ink-attention);
		font-size: 13px;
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
