<script lang="ts" generics="R, P extends { items: R[]; next?: string; info: Schema['Info'] }">
	/** A list that comes in pages: its rows, more of them, and a file with all. */
	import type { Snippet } from 'svelte';
	import type { Schema } from '../api/client.ts';
	import { exportAll } from '../ask/exports.ts';
	import { count } from '../format.ts';
	import type { PanelPin } from '../frame/actions.ts';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import { period } from '../time.ts';
	import ChartPanel from './ChartPanel.svelte';
	import { distinct } from './distinct.ts';
	import { MOST_PAGES, type usePages } from './pages.svelte.ts';

	interface Props {
		title: string;
		note: string;
		pages: ReturnType<typeof usePages<P>>;
		/** What the file is asked for. */
		file: Parameters<typeof exportAll>[0];
		pin: PanelPin;
		/** The server orders the list. Sorting the rows that happen to be here would look like the order of all of them. */
		cols: readonly Omit<Col<R>, 'sort'>[];
		/** What a row is about. A second row about the same is left out. Without it all rows stay. */
		same?: (row: R) => string;
		/** The height of the table. */
		height: number;
		/** Whether the list stays when it has no rows, because a choice of its own took them away. */
		stays?: boolean;
		nothing?: string;
		tools?: Snippet;
		above?: Snippet<[P]>;
	}
	let {
		title,
		note,
		pages,
		file,
		pin,
		cols,
		same,
		height,
		stays = false,
		nothing,
		tools: own,
		above
	}: Props = $props();
	const first = $derived(pages.data?.pages[0]);
	const all = $derived(pages.data?.pages.flatMap((p) => p.items) ?? []);
	const rows = $derived(same ? distinct(all, same) : all);
	const places = $derived(new Map(rows.map((r, i) => [r, String(i)])));
</script>

<ChartPanel
	{title}
	{note}
	height={Math.min(height, 420)}
	ask={pages}
	{pin}
	info={first?.info}
	empty={() => rows.length === 0 && !stays}
>
	{#snippet tools()}
		{@render own?.()}
		<button class={['control small', { crowded: own }]} onclick={() => void exportAll(file)}>
			Save all as CSV
		</button>
	{/snippet}
	{#if first}{@render above?.(first)}{/if}
	<DataTable
		caption="List of {title.toLowerCase()}"
		{cols}
		{rows}
		key={(r) => places.get(r) ?? ''}
		{height}
		{...nothing ? { nothing } : {}}
	/>
	<p>
		{count(rows.length)} shown{#if first}, of {period(
				Date.parse(first.info.from),
				Date.parse(first.info.to)
			)}{/if}.
		{#if pages.hasNextPage}
			<button
				class="quiet"
				aria-disabled={pages.isFetchingNextPage}
				onclick={() => pages.isFetchingNextPage || void pages.fetchNextPage()}
			>
				{pages.isFetchingNextPage ? 'Loading more' : 'Show more'}
			</button>
		{:else if (pages.data?.pages.length ?? 0) >= MOST_PAGES}
			The list ends here. Select less, or save all of them.
		{/if}
	</p>
</ChartPanel>

<style>
	p {
		margin: 0;
		padding-top: 8px;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
	.small {
		height: max(28px, var(--touch));
		font-size: 13px;
	}
	.quiet {
		white-space: nowrap;
	}
	@media (max-width: 760px) {
		.crowded {
			display: none;
		}
	}
</style>
