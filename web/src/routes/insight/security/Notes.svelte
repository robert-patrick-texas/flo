<script lang="ts">
	/** What the lists below leave out or could not compare. The first answer has its own notice above. */
	import type { Schema } from '#lib/api/client.ts';
	import { notesOf } from './security.ts';

	let { infos }: { infos: readonly (Schema['Info'] | undefined)[] } = $props();
	const notes = $derived(notesOf(infos));
</script>

{#if notes.length > 0}
	<div class="t-panel" role="status">
		{#each notes as note (note)}<p>{note}</p>{/each}
	</div>
{/if}

<style>
	div {
		margin: 0 0 16px;
		padding: 9px 14px;
		border-radius: min(var(--radius-small), 8px);
		color: var(--ink-secondary);
		font-size: 13.5px;
	}
	p {
		margin: 0;
	}
</style>
