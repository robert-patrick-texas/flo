<script lang="ts" generics="R">
	/**
	 * A panel with one list of the API: its filters, its rows, and the next page. A list that is not all here is not sorted: the
	 * first of 500 loaded rows need not be the first of all.
	 */
	import type { Snippet } from 'svelte';
	import { count } from '../format.ts';
	import Panel from '../frame/Panel.svelte';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import type { Listed } from './lists.ts';

	interface Props {
		title: string;
		ask: Listed<R>;
		cols: readonly Col<R>[];
		key: (row: R) => string;
		/** What to say, and what to do next, when the list is empty. */
		nothing: string;
		order?: string;
		height?: number;
		chosen?: (row: R) => boolean;
		filters?: Snippet;
		tools?: Snippet;
		/** Under the filters: what to do with the chosen rows. */
		above?: Snippet<[R[]]>;
	}
	let {
		title,
		ask,
		cols,
		key,
		nothing,
		order = '',
		height = 620,
		chosen,
		filters,
		tools,
		above
	}: Props = $props();
	const all = $derived(!ask.hasNextPage);
	const shown = $derived(all ? cols : (cols.map((c) => ({ ...c, sort: undefined })) as Col<R>[]));
</script>

{#if filters}<div class="filters">{@render filters()}</div>{/if}
<Panel {title} {ask} {tools} {height} note={ask.data ? count(ask.data.total) : undefined}>
	{#snippet children(list)}
		{@render above?.(list.items)}
		<div class="list">
			<DataTable
				caption={title}
				cols={shown}
				rows={list.items}
				{key}
				{height}
				{nothing}
				{chosen}
				order={all ? order : ''}
			/>
		</div>
		{#if !all}<p class="more">
				Showing {count(list.items.length)} of {count(list.total)}
				<button
					class="control"
					aria-disabled={ask.isFetchingNextPage}
					onclick={() => !ask.isFetchingNextPage && void ask.fetchNextPage()}
				>
					{ask.isFetchingNextPage ? 'Loading' : 'Show more'}
				</button>
			</p>{/if}
	{/snippet}
</Panel>

<style>
	/* Words for the screen reader stand absolute in their cells. Without this they leave the box that scrolls, and the page
	   grows as long as the whole list. */
	.list :global(.scroll) {
		position: relative;
	}
	.filters {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px 16px;
		margin-bottom: 12px;
	}
	.more {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 12px;
		margin: 12px 0 0;
		color: var(--ink-secondary);
	}
</style>
