<script lang="ts">
	/** Below a list that is not all here: how much of it is, and the next page. */
	import { count } from '../format.ts';

	interface Props {
		ask: {
			readonly data?: { readonly more?: boolean | undefined; readonly total: number } | undefined;
			readonly isFetchingNextPage: boolean;
			readonly isPlaceholderData: boolean;
			fetchNextPage: () => unknown;
		};
		/** How many rows are here. */
		shown: number;
		/** Which list, where the page has several. */
		of?: string;
	}
	let { ask, shown, of }: Props = $props();
	/** While a new filter is on its way, the next page would be that of the old one. */
	const waits = $derived(ask.isFetchingNextPage || ask.isPlaceholderData);
</script>

{#if ask.data?.more}<p>
		Showing {count(shown)} of {count(ask.data.total)}
		<button
			class="control"
			aria-disabled={waits}
			onclick={() => !waits && void ask.fetchNextPage()}
		>
			{waits ? 'Loading' : 'Show more'}{#if of}<span class="sr-only">: {of}</span>{/if}
		</button>
	</p>{/if}

<style>
	p {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 12px;
		margin: 12px 0 0;
		color: var(--ink-secondary);
	}
</style>
