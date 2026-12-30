<script lang="ts" generics="R, O extends string">
	/**
	 * A panel with one list of the API: its filters, its rows, and the next page. A list that is all here is sorted here. Of a
	 * longer one the first 500 rows need not be the first of all, so the server sorts it.
	 */
	import type { Snippet } from 'svelte';
	import { ApiProblem } from '../api/client.ts';
	import { distinct } from '../explore/distinct.ts';
	import { count } from '../format.ts';
	import Panel from '../frame/Panel.svelte';
	import { troubleOf } from '../frame/states.ts';
	import { notices } from '../state/notices.svelte.ts';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import type { Listed } from './lists.ts';

	interface Props {
		title: string;
		ask: Listed<R, O>;
		/** Each column with `sort` has its name in the contract as its ID, where the server sorts the list. */
		cols: readonly Col<R, [O] extends [never] ? string : O>[];
		key: (row: R) => string;
		/** What to say, and what to do next, when the list is empty. */
		nothing: string;
		/** The order at first, where the server does not sort. usePages takes it where it does. */
		order?: string;
		height?: number;
		chosen?: (row: R) => boolean;
		filters?: Snippet;
		tools?: Snippet;
		/** Under the filters: what to do with the chosen rows. */
		above?: Snippet<[R[]]>;
		/** A sentence about a row, on a line of its own below it. */
		note?: (row: R) => string;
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
		above,
		note
	}: Props = $props();
	const plain = $derived(cols.map((c) => ({ ...c, sort: undefined })));
	const waits = $derived(ask.isFetchingNextPage || ask.isPlaceholderData);

	/** The newest order that the server gave for a list that it sorts, or '' for the usual one. */
	let good: O | '' | undefined;
	/** The order that the server refused for so many rows, until somebody chooses another one. */
	let wish: O | '' | undefined;
	/**
	 * When an order fails, the list goes back to the good one: the head of the table is there again. The one that was refused for
	 * too many rows comes back when a filter makes the list short.
	 */
	$effect(() => {
		const { by, error } = ask;
		if (!by) return;
		if (!error) {
			if (!ask.data || ask.isPlaceholderData) return;
			if (by.now !== good) wish = undefined;
			if (ask.data.more) good = by.now;
			else if (wish) by.now = wish;
			return;
		}
		// Too many rows for the order that was good for fewer, or that the page begins with. The usual one takes any number.
		const tooMany = error instanceof ApiProblem && error.problem.status === 422;
		if (tooMany) wish = by.now;
		if (tooMany && (good === undefined || by.now === good)) good = '';
		if (good === undefined || by.now === good) return;
		const { title, next } = troubleOf(error);
		notices.say(`${title} ${next}`, { bad: true });
		by.now = good;
	});
</script>

{#if filters}<div class="filters">{@render filters()}</div>{/if}
<Panel {title} {ask} {tools} {height} note={ask.data ? count(ask.data.total) : undefined}>
	{#snippet children(list)}
		{const rows = $derived(distinct(list.items, key))}
		{@render above?.(rows)}
		<div class="list">
			<DataTable
				caption={title}
				cols={list.more && !ask.by ? plain : cols}
				{rows}
				{key}
				{height}
				{nothing}
				{chosen}
				{note}
				bind:order={
					() => (ask.by ? ask.by.now : list.more ? '' : order),
					(to) => (ask.by ? (ask.by.now = to as O) : (order = to))
				}
				onorder={list.more ? () => undefined : undefined}
			/>
		</div>
		{#if list.more}<p class="more">
				Showing {count(rows.length)} of {count(list.total)}
				<button
					class="control"
					aria-disabled={waits}
					onclick={() => !waits && void ask.fetchNextPage()}
				>
					{waits ? 'Loading' : 'Show more'}
				</button>
			</p>{/if}
	{/snippet}
</Panel>

<style>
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
