<script module lang="ts">
	import type { Snippet } from 'svelte';
	import type { SortValue } from './sort.ts';

	interface Head<R> {
		id: string;
		name: string;
		/** The words of a cell. */
		text?: (row: R) => string;
		/** Or its content, for a badge, a switch or a button. */
		cell?: Snippet<[R]>;
		href?: (row: R) => string | undefined;
		right?: boolean;
		/** Its words stay on one line, such as a time. */
		whole?: boolean;
		/** Goes first on a small screen. */
		minor?: boolean;
	}
	/** Without `sort` a column cannot be sorted. Where the server sorts too, O has the names that it knows. */
	export type Col<R, O extends string = string> = Head<R> &
		({ sort?: undefined } | { id: O; sort: (row: R) => SortValue });
</script>

<script lang="ts" generics="R">
	/** A table for every list of flo: its head stays in place, a click on a head sorts, and numbers stand at the right. */
	import { count } from '../format.ts';
	import { tipOfHead } from '../help/terms.ts';
	import { sorted } from './sort.ts';

	interface Props {
		caption: string;
		cols: readonly Col<R>[];
		rows: readonly R[];
		key: (row: R) => string;
		/** Shows this many rows first, and more on a click: each row can have several places where the keyboard stops. */
		first?: number;
		/** Higher tables scroll inside. */
		height?: number;
		/** The column that sorts at first. "-3" is column 3, the largest first. */
		order?: string;
		/** The rows come in this order, and are not sorted here. */
		onorder?: (order: string) => void;
		/** In the place of the rows, when there are none. */
		nothing?: string;
		chosen?: (row: R) => boolean;
		/** A sentence about a row, on a line of its own below it. */
		note?: (row: R) => string;
	}
	let {
		caption,
		cols,
		rows,
		key,
		first = Infinity,
		height,
		order = $bindable(''),
		onorder,
		nothing = 'Nothing here yet.',
		chosen,
		note
	}: Props = $props();
	const by = $derived(cols.find((c) => c.id === order.replace(/^-/, '')));
	const down = $derived(order.startsWith('-'));
	const all = $derived(by?.sort && !onorder ? sorted(rows, by.sort, down) : rows);
	let more = $state(0);
	const list = $derived(all.slice(0, first + more));
	function sort(c: Col<R>): void {
		const was = order.replace(/^-/, '') === c.id;
		// Numbers begin with the largest, and names with A.
		order = was ? (down ? c.id : `-${c.id}`) : c.right ? `-${c.id}` : c.id;
		onorder?.(order);
		box?.scrollTo({ top: 0 });
	}
	let box = $state<HTMLElement>();
	/** Whether more of it stands at the right: there it fades. */
	let cut = $state(false);
	function watch(el: HTMLElement): () => void {
		const look = (): void => void (cut = el.scrollWidth - el.clientWidth - el.scrollLeft > 1);
		const size = new ResizeObserver(look);
		for (const part of [el, ...el.children]) size.observe(part);
		el.addEventListener('scroll', look, { passive: true });
		return () => size.disconnect();
	}
	const sorting = $derived((c: Col<R>) =>
		by?.id !== c.id ? undefined : down ? 'descending' : 'ascending'
	);
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
<div
	class={['scroll', { cut }]}
	{@attach watch}
	bind:this={box}
	style:max-height={height ? `${height}px` : undefined}
	tabindex="0"
	role="region"
	aria-label={caption}
>
	<table>
		<caption class="sr-only">{caption}</caption>
		<thead>
			<tr>
				{#each cols as c (c.id)}
					{const tip = $derived(tipOfHead(c.name))}
					<!-- Without a button, the head itself takes the focus: a tip is for the keyboard too. -->
					<th
						scope="col"
						class={{ right: c.right, minor: c.minor }}
						aria-sort={sorting(c)}
						data-tip={c.sort ? undefined : tip}
						tabindex={tip && !c.sort ? 0 : undefined}
					>
						{#if c.sort}<button data-tip={tip} onclick={() => sort(c)}>
								{c.name}<span aria-hidden="true">
									{by?.id === c.id ? (down ? ' ↓' : ' ↑') : ''}
								</span>
							</button>{:else}{c.name}{/if}
					</th>
				{/each}
			</tr>
		</thead>
		<tbody>
			{#each list as r (key(r))}
				<tr class={{ 't-selected': chosen?.(r) }}>
					{#each cols as c (c.id)}
						{const href = $derived(c.href?.(r))}
						<td class={{ right: c.right, whole: c.whole, minor: c.minor }}>
							{#if c.cell}{@render c.cell(r)}{:else if href}<a {href}>
									{c.text?.(r)}
								</a>{:else}{c.text?.(r)}{/if}
						</td>
					{/each}
				</tr>
				{#if note?.(r)}<tr class="note"><td colspan={cols.length}>{note(r)}</td></tr>{/if}
			{:else}
				<tr><td class="none" colspan={cols.length}>{nothing}</td></tr>
			{/each}
		</tbody>
	</table>
</div>
{#if all.length > first}
	<p>
		{count(list.length)} of {count(all.length)} shown.
		<button
			class="quiet"
			aria-disabled={list.length === all.length}
			onclick={() => list.length < all.length && (more += first)}
		>
			Show more<span class="sr-only">: {caption}</span>
		</button>
	</p>
{/if}

<style>
	/* Words for the screen reader stand absolute in a cell. Without a position here they leave the box that scrolls, and the
	   page grows as long as the whole list. */
	.scroll {
		position: relative;
		overflow: auto;
	}
	.scroll:focus-visible {
		outline: 2px solid var(--focus-ring);
		outline-offset: -2px;
	}
	.cut {
		mask-image: linear-gradient(to left, transparent, #000 44px);
	}
	table {
		width: 100%;
		border-collapse: collapse;
		background: none;
		font-size: 13px;
	}
	th,
	td {
		padding: 8px 12px 8px 0;
		border: 0;
		border-bottom: 1px solid var(--border);
		background: none;
		text-align: left;
		vertical-align: top;
	}
	th {
		position: sticky;
		z-index: 1;
		top: 0;
		padding-block: 6px;
		background: var(--surface);
		color: var(--ink-muted);
		font-size: 12px;
		font-weight: 400;
		vertical-align: middle;
		white-space: nowrap;
	}
	th button {
		min-height: var(--touch);
		padding: 0;
		border: 0;
		background: none;
		color: inherit;
		font: inherit;
	}
	th button:hover,
	th[aria-sort] {
		color: var(--ink);
	}
	.right {
		text-align: right;
		font-variant-numeric: tabular-nums;
	}
	.right,
	.whole {
		white-space: nowrap;
	}
	th:last-child,
	td:last-child {
		padding-right: 4px;
	}
	p {
		margin: 0;
		padding-top: 8px;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
	.none {
		padding: 24px 0;
		color: var(--ink-secondary);
		text-align: center;
	}
	tr:has(+ .note) td {
		border-bottom: 0;
	}
	.note td {
		padding-top: 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
	@media (max-width: 760px) {
		.minor {
			display: none;
		}
		/* A day and its time are two lines there, and none of them breaks inside. */
		.whole {
			min-width: 12ch;
			white-space: normal;
			overflow-wrap: normal;
		}
	}
</style>
