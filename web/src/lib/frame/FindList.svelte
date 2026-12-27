<script lang="ts">
	/** Type to find, click or Enter to choose. It stands in a Pop. */
	import { createQuery } from '@tanstack/svelte-query';
	import { count } from '../format.ts';
	import Icon from './Icon.svelte';
	import type { Option, PickerOf } from './pickers.ts';

	interface Props {
		label: string;
		/** The words of the field, for a screen reader. */
		find: string;
		placeholder?: string;
		/** Tells its lists from those of another one. */
		key: string;
		load: PickerOf['load'];
		/** What is typed. */
		text: string;
		/** The IDs that are chosen, where several can be. */
		picked?: readonly string[];
		onchoose: (o: Option) => void;
	}
	let {
		label,
		find,
		placeholder = 'Find',
		key,
		load,
		text = $bindable(),
		picked,
		onchoose
	}: Props = $props();
	const id = $props.id();
	let at = $state(0);
	/** Enter was pressed before the list of what is typed was here. */
	let early = $state(false);
	const list = createQuery(() => ({
		queryKey: ['pick', key, text.trim()],
		queryFn: ({ signal }: { signal: AbortSignal }) => load(text.trim(), signal)
	}));
	const options = $derived(list.data?.options ?? []);
	/** Until then the rows are those of the text before. */
	const ready = $derived(list.data !== undefined && !list.isPlaceholderData);
	const more = $derived((list.data?.total ?? 0) - options.length);

	const choose = (o: Option | undefined): void => void (o && onchoose(o));
	$effect(() => {
		if (!early || !ready) return;
		early = false;
		choose(options[0]);
	});
	function press(e: KeyboardEvent): void {
		const by = { ArrowDown: 1, ArrowUp: -1 }[e.key];
		if (by === undefined && e.key !== 'Enter') return;
		if (!ready) early ||= e.key === 'Enter';
		else if (by === undefined) choose(options[at]);
		else at = Math.max(0, Math.min(options.length - 1, at + by));
		e.preventDefault();
		document.getElementById(`${id}-${at}`)?.scrollIntoView({ block: 'nearest' });
	}
</script>

<div>
	<input
		type="text"
		role="combobox"
		{placeholder}
		aria-label={find}
		aria-expanded="true"
		aria-controls="{id}-list"
		aria-autocomplete="list"
		aria-activedescendant={options.length > 0 ? `${id}-${at}` : undefined}
		autocomplete="off"
		spellcheck="false"
		maxlength="200"
		bind:value={text}
		oninput={() => ((at = 0), (early = false))}
		onkeydown={press}
	/>
	{#if list.error}
		<p role="alert">{list.error.message}</p>
	{:else if list.data && options.length === 0}
		<p>Nothing has this name.</p>
	{/if}
	<ul id="{id}-list" role="listbox" aria-label={label} aria-multiselectable={picked && 'true'}>
		{#each options as o, i (o.id)}
			<!-- The input has the focus and takes the keys. -->
			<!-- svelte-ignore a11y_click_events_have_key_events -->
			<li
				id="{id}-{i}"
				role="option"
				class={{ at: i === at }}
				aria-selected={picked ? picked.includes(o.id) : i === at}
				onpointerdown={(e) => e.preventDefault()}
				onclick={() => ((at = i), choose(o))}
			>
				{#if picked}<span class="mark">
						{#if picked.includes(o.id)}<Icon name="check" size={14} />{/if}
					</span>{/if}{o.name}{#if o.detail}<small>{o.detail}</small>{/if}
			</li>
		{/each}
	</ul>
	{#if more > 0}<p>{count(more)} more. Type a part of the name.</p>{/if}
</div>

<style>
	div {
		width: min(320px, calc(100vw - 44px));
	}
	input {
		width: 100%;
		height: max(32px, var(--touch));
		padding: 0 10px;
		border: 1px solid var(--edge-control);
		border-radius: 5px;
		background: var(--surface);
		color: var(--ink);
	}
	ul {
		max-height: 320px;
		margin: 6px 0 0;
		padding: 0;
		overflow: auto;
		list-style: none;
		font-size: 13px;
	}
	li {
		display: flex;
		align-items: center;
		gap: 6px;
		min-height: max(28px, var(--touch));
		padding: 3px 8px 3px 4px;
		border-radius: 4px;
		cursor: pointer;
		white-space: nowrap;
		overflow: hidden;
	}
	li:hover {
		background: var(--surface-alt);
	}
	li.at {
		background: var(--tint);
	}
	[aria-multiselectable] [aria-selected='true'] {
		font-weight: 600;
	}
	small {
		color: var(--ink-muted);
		font-weight: 400;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.mark {
		width: 14px;
		flex: none;
		color: var(--ink-link);
	}
	p {
		margin: 8px 6px 4px;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
</style>
