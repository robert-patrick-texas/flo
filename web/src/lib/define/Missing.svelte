<script lang="ts">
	/** Said in a form when a list of names did not come. */
	import type { Names } from './names.svelte.ts';
	let { names }: { names: Names } = $props();
</script>

{#if names.failed}
	<p role="alert">Some lists did not come, so there is less to choose from. Open the page again.</p>
{/if}

<style>
	p {
		margin: 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
		line-height: 18px;
	}
</style>
