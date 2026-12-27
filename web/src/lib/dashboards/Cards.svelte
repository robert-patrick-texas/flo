<script lang="ts">
	/** The list around cards. */
	import type { Snippet } from 'svelte';
	let { children, old = false }: { children: Snippet; old?: boolean } = $props();
</script>

<ul class={{ old }}>{@render children()}</ul>

<style>
	ul {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(min(280px, 100%), 1fr));
		gap: 16px;
		margin: 0;
		padding: 0;
		list-style: none;
		transition: opacity 160ms var(--ease);
	}
	/* The answer to the question before. */
	.old {
		opacity: 0.55;
	}
</style>
