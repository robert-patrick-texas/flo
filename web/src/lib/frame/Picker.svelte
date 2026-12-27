<script lang="ts">
	/** One picker of the selection: type to find, click or Enter to choose. Several values of one kind widen it. */
	import { createQuery } from '@tanstack/svelte-query';
	import { count } from '../format.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { learn } from '../state/names.svelte.ts';
	import Icon from './Icon.svelte';
	import type { Option, PickerOf } from './pickers.ts';
	import Pop from './Pop.svelte';

	let { of }: { of: PickerOf } = $props();
	const id = $props.id();
	let open = $state(false);
	let find = $state('');
	let at = $state(0);
	/** Enter was pressed before the list of what is typed was here. */
	let early = $state(false);
	const list = createQuery(() => ({
		queryKey: ['pick', of.field, find.trim()],
		enabled: open,
		queryFn: ({ signal }: { signal: AbortSignal }) => of.load(find.trim(), signal)
	}));
	const options = $derived(list.data?.options ?? []);
	/** Until then the rows are those of the text before. */
	const ready = $derived(list.data !== undefined && !list.isPlaceholderData);
	const picked = $derived(focus.picked(of.field));
	const more = $derived((list.data?.total ?? 0) - options.length);

	function choose(o: Option | undefined): void {
		if (!o) return;
		learn(of.field, o.id, o.detail && of.field !== 'interface' ? `${o.name} ${o.detail}` : o.name);
		focus.toggle(of.field, o.id, undefined, true);
	}
	$effect(() => {
		if (!early || (open && !ready)) return;
		early = false;
		if (open) choose(options[0]);
	});
	function key(e: KeyboardEvent): void {
		const by = { ArrowDown: 1, ArrowUp: -1 }[e.key];
		if (by === undefined && e.key !== 'Enter') return;
		if (!ready) early ||= e.key === 'Enter';
		else if (by === undefined) choose(options[at]);
		else at = Math.max(0, Math.min(options.length - 1, at + by));
		e.preventDefault();
		document.getElementById(`${id}-${at}`)?.scrollIntoView({ block: 'nearest' });
	}
</script>

<Pop text={of.name} look="control bare" bind:open>
	<div class="picker">
		<input
			type="text"
			role="combobox"
			placeholder="Find"
			aria-label="Find: {of.name}"
			aria-expanded="true"
			aria-controls="{id}-list"
			aria-autocomplete="list"
			aria-activedescendant={options.length > 0 ? `${id}-${at}` : undefined}
			autocomplete="off"
			spellcheck="false"
			maxlength="200"
			bind:value={find}
			oninput={() => ((at = 0), (early = false))}
			onkeydown={key}
		/>
		{#if list.error}
			<p class="say">{list.error.message}</p>
		{:else if list.data && options.length === 0}
			<p class="say">Nothing has this name.</p>
		{/if}
		<ul id="{id}-list" role="listbox" aria-label={of.name} aria-multiselectable="true">
			{#each options as o, i (o.id)}
				<!-- The input has the focus and takes the keys. -->
				<!-- svelte-ignore a11y_click_events_have_key_events -->
				<li
					id="{id}-{i}"
					role="option"
					class={{ at: i === at }}
					aria-selected={picked.includes(o.id)}
					onpointerdown={(e) => e.preventDefault()}
					onclick={() => ((at = i), choose(o))}
				>
					<span class="mark">
						{#if picked.includes(o.id)}<Icon name="check" size={14} />{/if}
					</span>{o.name}{#if o.detail}<small>{o.detail}</small>{/if}
				</li>
			{/each}
		</ul>
		{#if more > 0}<p class="say">{count(more)} more. Type a part of the name.</p>{/if}
	</div>
</Pop>

<style>
	.picker {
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
	li[aria-selected='true'] {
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
	.say {
		margin: 8px 6px 4px;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
</style>
