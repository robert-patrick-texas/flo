<script lang="ts">
	/** The top of a page of definitions: its answer, what it is for, and its buttons. */
	import type { Snippet } from 'svelte';
	interface Props {
		title: string;
		headline?: string | undefined;
		lead: string;
		children: Snippet;
	}
	let { title, headline, lead, children }: Props = $props();
</script>

<div class="top">
	<div>
		<h1>
			{#if headline}<span class="of">{title}:</span> {headline}{:else}{title}{/if}
		</h1>
		<p class="lead">{lead}</p>
	</div>
	<div class="actions">{@render children()}</div>
</div>

<style>
	.top {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		gap: 12px 32px;
		align-items: start;
		margin-bottom: 18px;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
		padding-top: 6px;
	}
	@media (max-width: 760px) {
		.top {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
