<script lang="ts">
	/** The choices above a chart at full size. They stand in the address of the page, so a shared link has them. */
	import type { Snippet } from 'svelte';
	let { children, note }: { children: Snippet; note?: string | undefined } = $props();
</script>

<div class="choices">
	{@render children()}
	{#if note}<span>{note}</span>{/if}
</div>

<style>
	.choices {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px 20px;
		margin-bottom: 12px;
	}
	span {
		color: var(--ink-muted);
		font-size: 12.5px;
	}
</style>
