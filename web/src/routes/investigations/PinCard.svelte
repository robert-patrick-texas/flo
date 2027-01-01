<script lang="ts">
	/** One pinned chart with its note, and what a person can do with it. */
	import type { Snippet } from 'svelte';
	import type { Asked } from '#lib/ask/ask.ts';
	import type { Schema } from '#lib/api/client.ts';
	import { numbersOf } from '#lib/dashboards/numbers.ts';
	import { covered } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import { missing, selected } from '#lib/frame/states.ts';
	import { need } from '#lib/state/names.svelte.ts';
	import NumbersTable from '#lib/table/NumbersTable.svelte';
	import { at } from '#lib/time.ts';
	import { answerOf, infoOf, isQuery, lookOfPin, periodOf, pinOf, type Pin } from './pins.ts';
	import PinPicture from './PinPicture.svelte';
	import { reopen } from './store.svelte.ts';
	import { tableOf } from './tables.ts';

	interface Props {
		pin: Pin;
		/** Further buttons, for those who may change it. */
		children?: Snippet;
	}
	let { pin, children }: Props = $props();
	const look = $derived(lookOfPin(pin));
	const question = $derived(isQuery(pin) ? (pin.ask as unknown as Schema['Query']) : undefined);
	const numbers = $derived(() => (look ? numbersOf(look, answerOf(pin)) : tableOf(pin)));
	/** The answer is here already: the panel gets it as one that has just arrived. */
	const ask: Asked<{ info?: Schema['Info']; asked?: Schema['Query'] }> = $derived({
		data: { ...pin.answer, ...(question ? { asked: question } : {}) },
		error: null,
		isFetching: false,
		isPlaceholderData: false,
		refetch: () => undefined
	});
	const info = $derived(infoOf(pin));
	const lacks = $derived(missing(info));
	const terms = $derived((pin.ask as Partial<Schema['Focus']>).selection ?? []);
	const search = $derived((pin.ask as Partial<Schema['Focus']>).search);
	$effect(() => need(terms));
	$effect(() => void pinOf.set(pin.ask, pin));
</script>

<article id={pin.id}>
	<Panel
		title={pin.title}
		note={periodOf(pin)}
		{ask}
		table={numbers}
		{...question ? { question } : {}}
	>
		<p class="about">
			{#if terms.length > 0 || !search}<span>{selected(terms)}</span>{/if}
			{#if search}<span>“{search}”</span>{/if}
			{#if info && info.coverage.status !== 'complete'}
				<span class="less" title={lacks.join(' ')}>
					<span aria-hidden="true">●&nbsp;</span>{covered(info.coverage)}<span class="sr-only">
						. {lacks.join(' ')}
					</span>
				</span>
			{:else}
				{#each lacks as line, i (i)}<span>{line}</span>{/each}
			{/if}
			{#if info?.demo}<span class="less">Demo network</span>{/if}
			{#if pin.cut}<span>Only the first rows were kept</span>{/if}
		</p>
		{#if look}<PinPicture {pin} {look} />
		{:else}<NumbersTable numbers={numbers()} caption={pin.title} />{/if}
	</Panel>
	{#if pin.note}<p class="note">{pin.note}</p>{/if}
	<footer>
		<p>
			Pinned by {pin.by}, {at(pin.at)}.
			{#if pin.expired}<b>The detail behind it has expired.</b> These are the numbers from that time.{/if}
		</p>
		<div class="acts">
			<button
				class="quiet"
				aria-label="Open this view: {pin.title}"
				onclick={() => void reopen(pin)}
			>
				Open this view
			</button>
			{@render children?.()}
		</div>
	</footer>
</article>

<style>
	article {
		display: flex;
		flex-direction: column;
		min-width: 0;
		border: 1px solid var(--border);
		border-radius: min(var(--radius-small), 8px);
		background: var(--surface);
		scroll-margin-top: 16px;
	}
	/* The card is the frame, and the note belongs into it. */
	article > :global(.panel) {
		border-color: transparent;
		background: none;
		box-shadow: none;
	}
	p {
		margin: 0;
	}
	.about {
		display: flex;
		flex-wrap: wrap;
		gap: 2px 14px;
		margin-bottom: 10px;
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
	.less {
		color: var(--ink-warning);
	}
	.note {
		margin: 0 16px 12px;
		padding: 2px 0 2px 12px;
		border-left: 3px solid var(--edge-control);
		font-size: 14.5px;
		line-height: 21px;
		overflow-wrap: anywhere;
		white-space: pre-wrap;
	}
	footer {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 4px 16px;
		padding: 6px 10px 6px 16px;
		border-top: 1px solid var(--border);
		color: var(--ink-muted);
		font-size: 12.5px;
	}
	footer > p {
		flex: 1 1 260px;
	}
	b {
		color: var(--ink-warning);
		font-weight: 600;
	}
	.acts {
		display: flex;
		flex-wrap: wrap;
		gap: 2px;
	}
</style>
