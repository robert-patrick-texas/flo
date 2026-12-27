<script lang="ts">
	/** The first cell of a row: its name opens it, and below stand its word for a search, what uses it, and its state. */
	import type { Snippet } from 'svelte';
	import type { Stored } from './kinds.ts';
	import Refs from './Refs.svelte';
	interface Props {
		thing: Stored;
		/** What a person types in the search box: "label:contractors" */
		term?: string;
		before?: Snippet;
		more?: string | undefined;
	}
	let { thing, term, before, more }: Props = $props();
</script>

<div class={{ off: !thing.enabled }}>
	{@render before?.()}<a href="#{thing.id}">{thing.name}</a>
	{#if !thing.enabled}<b>Disabled</b>{/if}
	{#if term}<small>{term}</small>{/if}
	{#if more}<small>{more}</small>{/if}
	{#if thing.used_by?.length}<small>Used by <Refs refs={thing.used_by} most={2} /></small>{/if}
</div>

<style>
	div {
		min-width: 120px;
	}
	a {
		font-weight: 600;
	}
	small {
		display: block;
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
	b {
		margin-left: 6px;
		padding: 1px 7px;
		border: 1px solid var(--edge-attention);
		border-radius: 5px;
		background: var(--fill-attention);
		color: var(--ink-attention);
		font-size: 12px;
		font-weight: 600;
	}
	.off a {
		color: var(--ink-secondary);
	}
</style>
