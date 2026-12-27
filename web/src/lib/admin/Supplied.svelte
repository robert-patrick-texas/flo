<script lang="ts">
	/** Says that another tool supplies a thing, so that a change here does not last. */
	import { sourceName } from './sources.ts';
	let { source }: { source: string | undefined } = $props();
	/** What people enter in flo or give as a file is flo's own. */
	const OWN = new Set(['flo', 'csv']);
</script>

{#if source && !OWN.has(source)}<p>
		<span aria-hidden="true">◆</span> This comes from {sourceName(source)}. Change it there: the
		next import can take a change here back.
	</p>{/if}

<style>
	p {
		margin: 0;
		color: var(--ink-attention);
	}
</style>
