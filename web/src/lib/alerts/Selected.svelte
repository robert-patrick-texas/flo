<script lang="ts">
	/** The selection that a rule took over from the pages. Each part of it can be taken away. */
	import { chipText, need } from '../state/names.svelte.ts';
	import type { Term } from '../state/terms.ts';

	let { selection = $bindable() }: { selection: Term[] } = $props();
	$effect(() => need(selection));
</script>

<div>
	<span>Selection</span>
	<ul>
		{#each selection as t (t.field + (t.op ?? '') + t.values.join())}
			{const c = $derived(chipText(t))}
			<li>
				<button
					type="button"
					class="control"
					onclick={() => (selection = selection.filter((x) => x !== t))}
				>
					{c.kind}
					{c.value} <span aria-hidden="true">×</span><span class="sr-only">, remove</span>
				</button>
			</li>
		{/each}
	</ul>
</div>

<style>
	div {
		display: grid;
		gap: 5px;
		font-size: 13px;
		font-weight: 600;
	}
	ul {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
		margin: 0;
		padding: 0;
		list-style: none;
		font-weight: 400;
	}
</style>
