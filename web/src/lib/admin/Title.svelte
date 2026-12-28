<script lang="ts">
	/** The head of a page under Admin: its name, what it is for, and its main buttons. */
	import type { Snippet } from 'svelte';
	interface Props {
		title: string;
		/** An answer in the place of the name, such as "298 of 300 routers are sending". */
		says?: string | undefined;
		lead?: string | undefined;
		children?: Snippet;
	}
	let { title, says, lead, children }: Props = $props();
</script>

<svelte:head><title>{title} · flo</title></svelte:head>
<header>
	<div>
		<h1>{says ?? title}</h1>
		{#if lead}<p class="lead">{lead}</p>{/if}
	</div>
	{#if children}<div class="buttons">{@render children()}</div>{/if}
</header>

<style>
	header {
		display: flex;
		flex-wrap: wrap;
		align-items: end;
		justify-content: space-between;
		gap: 12px 24px;
		margin-bottom: 18px;
	}
	/* A long text takes a second line before the buttons do. */
	header > div:first-child {
		flex: 1 1 420px;
	}
	h1 {
		min-height: 0;
		font-size: 28px;
		line-height: 36px;
	}
	.buttons {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	.buttons :global(a) {
		text-decoration: none;
	}
	@media (max-width: 760px) {
		h1 {
			font-size: 24px;
			line-height: 30px;
		}
	}
</style>
