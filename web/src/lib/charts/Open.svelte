<script lang="ts">
	/** Opens the page of a thing from its row. The row itself narrows the selection. A host has a click in place of a link: toHost. */
	let {
		href,
		onclick,
		name
	}: { href: string | undefined; onclick?: (() => void) | undefined; name: string } = $props();
</script>

{#snippet arrow()}
	<svg viewBox="0 0 12 12" aria-hidden="true"><path d="M4 2.5h5.5V8M9.5 2.5L2.5 9.5" /></svg>
	<span class="sr-only">Open {name}</span>
{/snippet}
{#if href}<a class="open" {href} title="Open {name}">{@render arrow()}</a>
{:else if onclick}<button class="open" {onclick} title="Open {name}">{@render arrow()}</button>{/if}

<style>
	.open {
		position: absolute;
		right: -14px;
		top: 50%;
		translate: 0 -50%;
		display: grid;
		place-items: center;
		width: 24px;
		height: max(24px, var(--touch));
		padding: 0;
		border: 0;
		border-radius: 4px;
		color: var(--ink-link);
		background: var(--surface);
		opacity: 0;
	}
	:global(li:hover) > .open,
	.open:focus-visible {
		opacity: 1;
	}
	@media (pointer: coarse) {
		.open {
			opacity: 1;
			background: none;
		}
	}
	svg {
		width: 12px;
		height: 12px;
		fill: none;
		stroke: currentColor;
		stroke-width: 1.5;
	}
</style>
