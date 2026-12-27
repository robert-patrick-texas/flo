<script lang="ts" generics="T extends { id: number }, W extends string">
	/** A list of cards with a search, such as all dashboards. */
	import type { Snippet } from 'svelte';
	import type { Asked } from '../ask/ask.ts';
	import { count } from '../format.ts';
	import Said from '../frame/Said.svelte';
	import { troubleOf } from '../frame/states.ts';
	import Waiting from '../frame/Waiting.svelte';
	import Cards from './Cards.svelte';

	interface Props {
		title: string;
		/** "Find a dashboard", and the words in the field. */
		label: string;
		placeholder: string;
		find: string;
		choices: readonly (readonly [W, string])[];
		which: W;
		ask: Asked<{ items: readonly T[]; total: number; next?: string | undefined }>;
		nothing: string;
		/** How many are asked for, and the most that the API gives at once. */
		shown: number;
		most: number;
		more: () => void;
		/** "by name" */
		by: string;
		/** Buttons beside the search. */
		tools?: Snippet;
		card: Snippet<[T]>;
	}
	let {
		title,
		label,
		placeholder,
		find = $bindable(),
		choices,
		which = $bindable(),
		ask,
		nothing,
		shown,
		most,
		more,
		by,
		tools,
		card
	}: Props = $props();
</script>

<svelte:head><title>{title} · flo</title></svelte:head>
<main>
	<div class="top">
		<h1>{title}</h1>
		<input type="search" aria-label={label} {placeholder} maxlength={200} bind:value={find} />
		<div class="seg" role="group" aria-label="Which ones">
			{#each choices as [id, name] (id)}
				<button aria-pressed={which === id} onclick={() => (which = id)}>{name}</button>
			{/each}
		</div>
		{@render tools?.()}
	</div>
	{#if ask.error}
		<Said trouble={troubleOf(ask.error)} height={320} again={() => void ask.refetch()} />
	{:else if !ask.data}<Waiting height={320} />
	{:else if ask.data.items.length === 0}<Said height={320} {nothing} />
	{:else}
		{const n = $derived(ask.data.items.length)}
		<Cards old={ask.isPlaceholderData}>
			{#each ask.data.items as x (x.id)}{@render card(x)}{/each}
		</Cards>
		{#if ask.data.next && shown === most}
			<p class="more">These are {count(n)} of {count(ask.data.total)}. Find the others {by}.</p>
		{:else if ask.data.next}
			<button class="control more" onclick={more}>
				Show more: {count(n)} of {count(ask.data.total)}
			</button>
		{/if}
	{/if}
</main>

<style>
	.top {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 10px 12px;
		margin-bottom: 20px;
	}
	h1 {
		min-height: 0;
		margin-right: 12px;
		font-size: 28px;
		line-height: 36px;
	}
	input {
		width: min(260px, 100%);
		height: max(32px, var(--touch));
		padding: 0 10px;
		border: 1px solid var(--edge-control);
		border-radius: var(--corner);
		background: var(--surface);
		color: var(--ink);
	}
	.more {
		width: fit-content;
		margin: 20px auto 0;
	}
</style>
