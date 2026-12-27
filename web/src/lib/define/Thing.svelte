<script lang="ts" generics="T extends Stored, I extends Input">
	/** One definition beside the list: a form for whoever may change it, and the facts for everyone else. */
	import type { Snippet } from 'svelte';
	import { useGet } from '../ask/ask.ts';
	import type { Wrong } from '../forms/wrong.svelte.ts';
	import Icon from '../frame/Icon.svelte';
	import Said from '../frame/Said.svelte';
	import { troubleOf } from '../frame/states.ts';
	import Waiting from '../frame/Waiting.svelte';
	import { session } from '../state/session.svelte.ts';
	import Chips from './Chips.svelte';
	import Edit from './Edit.svelte';
	import type { NameOf } from './facts.ts';
	import History from './History.svelte';
	import type { Input, Kind, Stored } from './kinds.ts';
	import Refs from './Refs.svelte';
	import { at } from '../time.ts';

	interface Props {
		kind: Kind<T, I>;
		/** null: a new one. */
		id: number | null;
		/** "label" */
		word: string;
		name: NameOf;
		form: Snippet<[draft: I, wrong: Wrong, thing: T | undefined]>;
		/** More about it, for everyone. */
		about?: Snippet<[thing: T]> | undefined;
		dirty: boolean;
		oncancel: () => void;
		onclose: () => void;
		ondone: () => void;
	}
	let {
		kind,
		id,
		word,
		name,
		form,
		about,
		dirty = $bindable(),
		oncancel,
		onclose,
		ondone
	}: Props = $props();
	const title = $props.id();
	// A change begins with the revision of now, and never with one that this tab still has.
	const opened = performance.now();
	const stored = useGet(
		() => [kind.path, id, opened],
		(signal) => kind.get(id ?? 0, signal),
		() => id !== null
	);
	const thing = $derived(stored.data);
	const mine = $derived(session.may(kind.role) && !thing?.rest);
	/** The keyboard goes where the eye goes. */
	const enter = (node: HTMLElement): void => node.focus({ preventScroll: false });
</script>

<aside class="t-panel" aria-labelledby={title}>
	<header>
		<h2 id={title} tabindex="-1" {@attach enter}>
			{id === null ? `New ${word}` : (thing?.name ?? `One ${word}`)}
		</h2>
		<button type="button" class="icon-button" onclick={onclose}>
			<Icon name="close" /><span class="sr-only">Close</span>
		</button>
	</header>
	{#if id === null}
		<Edit {kind} {name} {form} bind:dirty onclose={oncancel} {ondone} />
	{:else if stored.error}
		<Said trouble={troubleOf(stored.error)} again={() => void stored.refetch()} />
	{:else if !thing}
		<Waiting reading="the {word}" />
	{:else}
		<p class="when">
			{thing.enabled
				? ''
				: `Disabled${thing.disabled_by ? ` by ${thing.disabled_by}` : ''}. `}Changed {at(
				thing.updated_at
			)}{thing.updated_by ? ` by ${thing.updated_by}` : ''}.
			{#if thing.used_by?.length}Used by <Refs refs={thing.used_by} />.{/if}
		</p>
		{#if mine}
			<Edit {kind} {thing} {name} {form} bind:dirty onclose={oncancel} {ondone} />
		{:else}
			{#if thing.rest}<p class="when">
					flo works this group out from the others, so nobody can change it.
				</p>{/if}
			<dl>
				{#each kind.facts(kind.input(thing as unknown as I), name) as f (f.name)}
					{#if f.list || f.text}
						<dt>{f.name}</dt>
						<dd>
							{#if f.list}<Chips items={f.list} most={20} />{:else}{f.text}{/if}
						</dd>
					{/if}
				{/each}
			</dl>
			<History {kind} {thing} {name} />
		{/if}
		{@render about?.(thing)}
	{/if}
</aside>

<style>
	aside {
		display: grid;
		gap: 14px;
		padding: 14px 18px 18px;
		border-radius: min(var(--radius-small), 8px);
	}
	header {
		display: flex;
		align-items: start;
		justify-content: space-between;
		gap: 12px;
	}
	h2 {
		margin: 2px 0 0;
		font: 600 17px/24px var(--font-body);
		letter-spacing: 0;
		overflow-wrap: anywhere;
	}
	h2:focus {
		outline: none;
	}
	.when {
		margin: -8px 0 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
		line-height: 18px;
	}
	dl {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr);
		gap: 8px 16px;
		margin: 0;
	}
	dt {
		color: var(--ink-secondary);
	}
	dd {
		margin: 0;
	}
</style>
