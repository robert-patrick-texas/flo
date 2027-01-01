<script lang="ts" generics="T">
	/**
	 * A chart with its title, its tools, the numbers behind it, and the states of its question. Loading, empty, failed and
	 * refused stay inside the panel, and the others go on.
	 *
	 *     <Panel title="Busiest sites" span={5} ask={sites} table={(a) => rankTable(a)} question={q}>
	 *         {#snippet children(answer)}<RankBars rows={ranked(answer)} />{/snippet}
	 *     </Panel>
	 */
	import { page } from '$app/state';
	import type { Snippet } from 'svelte';
	import type { Schema } from '../api/client.ts';
	import type { Asked } from '../ask/ask.ts';
	import About from '../help/About.svelte';
	import { hasAbout } from '../help/about.ts';
	import { focus } from '../state/focus.svelte.ts';
	import type { Numbers } from '../table/numbers.ts';
	import NumbersTable from '../table/NumbersTable.svelte';
	import type { PanelPin } from './actions.ts';
	import Icon from './Icon.svelte';
	import PanelMenu from './PanelMenu.svelte';
	import { recordsOf } from './periods.ts';
	import Said from './Said.svelte';
	import { nothing, troubleOf } from './states.ts';
	import Waiting from './Waiting.svelte';

	interface Props {
		title: string;
		note?: string | undefined;
		/** How to use it, for the page alone: a picture leaves it out. */
		hint?: string;
		/** Of 12 columns. */
		span?: number;
		ask: Asked<T>;
		children: Snippet<[T]>;
		tools?: Snippet;
		/** The numbers behind the chart or the list. A form has none, and no button for them. */
		table?: (data: T) => Numbers;
		/** What the chart asked: for "all rows", and for the entries of other parts of flo. */
		question?: Schema['Query'];
		/** Where another route than /query answers: what to pin. */
		pin?: PanelPin | undefined;
		/** Of the answer, where the data of the panel is something else. */
		info?: Schema['Info'] | undefined;
		/** Whether nothing matched. */
		empty?: (data: T) => boolean;
		/** Keeps the size while there is nothing to draw. */
		height?: number;
		/** Fewer and more: the numbers of rows to choose from, and the one now. */
		steps?: readonly number[];
		step?: number;
		stepNames?: readonly [string, string];
		/** The page with this chart at full size. */
		full?: string;
	}
	let {
		title,
		note,
		hint,
		span = 12,
		ask,
		children,
		tools,
		table,
		question,
		pin,
		info,
		empty,
		height,
		steps,
		step = $bindable(0),
		stepNames = ['Fewer rows', 'More rows'],
		full
	}: Props = $props();
	let asTable = $state(false);
	let body = $state<HTMLElement>();
	const at = $derived(steps?.findIndex((s) => s >= step) ?? -1);
	const go = (by: 1 | -1) => (): void => {
		step = steps?.[at + by] ?? step;
	};
	const facts = $derived(
		ask.data as { info?: Schema['Info']; asked?: Schema['Query'] } | undefined
	);
	const blank = $derived(ask.data !== undefined && (empty?.(ask.data) ?? false));
</script>

<section
	class="panel t-panel"
	style:--span={span}
	aria-label={title}
	aria-busy={ask.isFetching}
	bind:this={body}
>
	<header>
		<h2 class={{ long: /\S{25}/.test(title) }}>{title}</h2>
		{#if hasAbout(page.route.id, title)}<span data-not-in-picture><About {title} /></span>{/if}
		{#if note}<span class="note">{note}</span>{/if}
		{#if hint}<span class="note" data-not-in-picture>{hint}</span>{/if}
		<div class="tools" data-not-in-picture>
			{@render tools?.()}
			{#if steps}
				{#each [-1, 1] as const as by (by)}
					<button class="icon-button" aria-disabled={steps[at + by] === undefined} onclick={go(by)}>
						<span aria-hidden="true">{by < 0 ? '−' : '+'}</span><span class="sr-only">
							{stepNames[by < 0 ? 0 : 1]}: {title}
						</span>
					</button>
				{/each}
			{/if}
			{#if table}
				<button class="icon-button" aria-pressed={asTable} onclick={() => (asTable = !asTable)}>
					<Icon name="table" size={16} /><span class="sr-only">Table: {title}</span>
				</button>
			{/if}
			<PanelMenu
				{title}
				{question}
				{pin}
				asked={question && (facts?.asked ?? question)}
				{full}
				node={body}
				info={info ?? facts?.info}
				numbers={table && (() => (ask.data === undefined ? null : table(ask.data)))}
			/>
		</div>
	</header>
	{#if ask.error}
		<Said trouble={troubleOf(ask.error)} {height} again={() => void ask.refetch()} />
	{:else if ask.data === undefined || (blank && ask.isPlaceholderData)}
		<Waiting {height} reading={recordsOf(question?.time)} />
	{:else if blank}
		<!-- What the chart itself adds to its question is nothing that a person can take away. -->
		<Said nothing={nothing(focus.terms, info ?? facts?.info)} {height} />
	{:else}
		<div class={['body', { old: ask.isPlaceholderData }]}>
			{#if asTable && table}<NumbersTable
					numbers={table(ask.data)}
					caption={title}
				/>{:else}{@render children(ask.data)}{/if}
		</div>
	{/if}
</section>

<style>
	.panel {
		grid-column: span var(--span);
		display: flex;
		flex-direction: column;
		min-width: 0;
		padding: 12px 16px 14px;
		border-radius: min(var(--radius-small), 8px);
	}
	header {
		display: flex;
		align-items: center;
		gap: 4px 10px;
		min-height: 28px;
		margin-bottom: 8px;
	}
	h2 {
		margin: 0;
		font: 600 15px/20px var(--font-body);
		letter-spacing: 0;
	}
	/* A name of a file has no place to break. Other titles keep their words whole. */
	.long {
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.note {
		color: var(--ink-muted);
		font-size: 12.5px;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.tools {
		display: flex;
		align-items: center;
		gap: 2px;
		margin-left: auto;
		margin-right: -6px;
	}
	.body {
		display: flex;
		flex: 1;
		flex-direction: column;
		min-width: 0;
		transition: opacity 160ms var(--ease);
	}
	/* The answer to the question before. It stays until the new one is here. */
	.body.old {
		opacity: 0.55;
	}
	@media (max-width: 1080px) {
		.panel {
			grid-column: span 12;
		}
	}
	@media (max-width: 760px) {
		.panel {
			padding: 10px 12px 12px;
		}
		.tools {
			flex-wrap: wrap;
			justify-content: flex-end;
			min-width: 0;
		}
		.note {
			display: none;
		}
	}
</style>
