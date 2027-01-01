<script lang="ts" generics="P extends { next?: string }">
	/** The end of a list that comes in pages: how many rows are here, more of them, and what to do where the list ends. */
	import { count } from '../format.ts';
	import { MOST_PAGES, type usePages } from './pages.svelte.ts';

	interface Props {
		pages: ReturnType<typeof usePages<P>>;
		/** How many rows are here. */
		rows: number;
		/** What follows "12 shown", such as the period. */
		of?: string;
		/** What a person can do when the list ends before all rows are here. */
		else: string;
	}
	let { pages, rows, of = '', else: other }: Props = $props();
</script>

<p>
	{count(rows)} shown{of}.
	{#if pages.hasNextPage}
		<button
			class="quiet"
			aria-disabled={pages.isFetchingNextPage}
			onclick={() => pages.isFetchingNextPage || void pages.fetchNextPage()}
		>
			{pages.isFetchingNextPage ? 'Loading more' : 'Show more'}
		</button>
	{:else if (pages.data?.pages.length ?? 0) >= MOST_PAGES}
		The list ends here. Select less, or {other}.
	{/if}
</p>

<style>
	p {
		margin: 0;
		padding-top: 8px;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
	.quiet {
		white-space: nowrap;
	}
</style>
