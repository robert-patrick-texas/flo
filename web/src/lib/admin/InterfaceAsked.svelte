<script lang="ts">
	/** The proposals of flo as a panel of their own, on the pages of a router and of all interfaces. It is there only while one is open, or when flo cannot say. */
	import { api } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import { count } from '../format.ts';
	import Panel from '../frame/Panel.svelte';
	import InterfaceProposals from './InterfaceProposals.svelte';

	/** Only of this router. */
	let { router }: { router?: number } = $props();
	const open = useGet(
		() => ['interfaces', 'proposals', router],
		(signal) =>
			api.GET('/interfaces/proposals', {
				params: { query: router === undefined ? {} : { router } },
				signal
			})
	);
	const n = $derived(open.data?.items.length ?? 0);
</script>

{#if n > 0 || open.error}
	<div>
		<Panel title="Proposals" note={n > 0 ? count(n) : ''} ask={open}>
			{#snippet children(list)}<InterfaceProposals
					proposals={list.items}
					router={router === undefined}
				/>{/snippet}
		</Panel>
	</div>
{/if}

<style>
	div {
		margin-bottom: 16px;
	}
</style>
