<script lang="ts">
	/** A dashboard or a template in a list: its drawing, its name and what there is to know. All of it is the link. */
	import type { Snippet } from 'svelte';
	import type { Panel } from './looks.ts';
	import Sketch from './Sketch.svelte';

	interface Props {
		href: string;
		name: string;
		panels: readonly Panel[];
		/** Lines below the name. */
		children: Snippet;
		menu?: Snippet;
	}
	let { href, name, panels, children, menu }: Props = $props();
</script>

<li class="t-panel">
	<div class="sketch"><Sketch {panels} /></div>
	<div class="words">
		<a {href}>{name}</a>
		{@render children()}
	</div>
	{#if menu}<div class="menu">{@render menu()}</div>{/if}
</li>

<style>
	li {
		position: relative;
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		align-content: start;
		border-radius: min(var(--radius-small), 8px);
	}
	li:hover {
		border-color: var(--edge-control);
	}
	.sketch {
		grid-column: 1 / -1;
		padding: 12px 12px 0;
		overflow: hidden;
		border-bottom: 1px solid var(--border);
		border-radius: 7px 7px 0 0;
		background: var(--page);
	}
	.words {
		min-width: 0;
		padding: 10px 14px 12px;
		color: var(--ink-secondary);
		font-size: 12.5px;
		line-height: 18px;
	}
	.words :global(p) {
		margin: 2px 0 0;
	}
	a {
		color: var(--ink);
		font-size: 15px;
		font-weight: 600;
		overflow-wrap: anywhere;
		text-decoration: none;
	}
	a:hover {
		text-decoration: underline;
	}
	a::after {
		content: '';
		position: absolute;
		inset: 0;
		border-radius: 8px;
	}
	a:focus-visible {
		outline: none;
	}
	a:focus-visible::after {
		outline: 2px solid var(--focus-ring);
	}
	/* It stands above the link. */
	.menu {
		position: relative;
		padding: 8px 8px 0 0;
	}
</style>
