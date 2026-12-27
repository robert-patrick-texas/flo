<script lang="ts">
	/** The parts of one page. The open one stands in the address. */
	import { focus } from '../state/focus.svelte.ts';
	import type { Choice } from './words.ts';
	let { options, label }: { options: readonly Choice[]; label: string } = $props();
	const now = $derived(focus.option('show') ?? options[0]?.value);
</script>

<div class="seg" role="group" aria-label={label}>
	{#each options as o (o.value)}
		<button
			aria-pressed={now === o.value}
			onclick={() => focus.setOption('show', o.value === options[0]?.value ? null : o.value)}
		>
			{o.name}
		</button>
	{/each}
</div>

<style>
	.seg {
		flex-wrap: wrap;
		width: fit-content;
		margin-bottom: 16px;
	}
</style>
