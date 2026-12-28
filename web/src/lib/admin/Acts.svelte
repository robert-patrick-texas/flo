<script lang="ts">
	/** What a person can do with one row of a list. */
	import type { Snippet } from 'svelte';
	interface Props {
		/** The name of the thing, for the screen reader. */
		name: string;
		onchange?: () => void;
		ondelete?: () => void;
		children?: Snippet;
	}
	let { name, onchange, ondelete, children }: Props = $props();
</script>

<span class={{ many: children }}>
	{@render children?.()}
	{#if onchange}<button class="quiet" onclick={onchange}>
			Change<span class="sr-only"> {name}</span>
		</button>{/if}
	{#if ondelete}<button class="quiet" onclick={ondelete}>
			Delete<span class="sr-only"> {name}</span>
		</button>{/if}
</span>

<style>
	span {
		white-space: nowrap;
	}
	@media (max-width: 760px) {
		.many {
			white-space: normal;
		}
	}
	/* On the smallest phones the buttons stand below each other before the row leaves the screen. */
	@media (max-width: 380px) {
		span {
			white-space: normal;
		}
	}
</style>
