<script lang="ts">
	/** What a change would do, before it is saved. */
	import type { Schema } from '../api/client.ts';
	import { plural } from '../format.ts';
	import UsedBy from './UsedBy.svelte';
	import { touches } from './words.ts';
	let { effect }: { effect: Schema['Effect'] } = $props();
</script>

<section aria-label="What it would do">
	<p><b>{effect.summary}</b></p>
	<p>{touches(effect)}</p>
	{#if effect.records_changed}<p>
			{plural(effect.records_changed, 'stored record')} would be counted or named in another way.
		</p>{/if}
	{#if effect.warnings.length > 0}
		<ul>
			{#each effect.warnings as w, i (i)}<li><span aria-hidden="true">◆</span> {w}</li>{/each}
		</ul>
	{/if}
	<UsedBy refs={effect.used_by} />
</section>

<style>
	section {
		display: grid;
		gap: 6px;
		padding: 10px 14px;
		border: 1px solid var(--border);
		border-left: 3px solid var(--action);
		border-radius: var(--corner);
		background: var(--surface-alt);
		font-size: 13.5px;
	}
	p {
		margin: 0;
	}
	ul {
		margin: 0;
		padding: 0;
		color: var(--ink-attention);
		list-style: none;
	}
</style>
