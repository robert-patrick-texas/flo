<script lang="ts">
	/** The options of /etc/flo as they are in force. They are changed on the server, so this page only shows them. */
	import { api, type Schema } from '../api/client.ts';
	import type { Col } from '../table/DataTable.svelte';
	import Find from './Find.svelte';
	import Listing from './Listing.svelte';
	import { usePages } from './lists.ts';

	type Row = Schema['Option'];
	let find = $state('');
	const options = usePages(
		() => ['options'],
		(_, signal) => api.GET('/options', { signal })
	);
	/** The route gives all of them at once, so the page finds in them itself. */
	const found = $derived({
		data: options.data && list(options.data.items),
		error: options.error,
		isFetching: options.isFetching,
		isPlaceholderData: options.isPlaceholderData,
		hasNextPage: options.hasNextPage,
		isFetchingNextPage: options.isFetchingNextPage,
		refetch: () => options.refetch(),
		fetchNextPage: () => options.fetchNextPage()
	});
	function list(all: readonly Row[]): { items: Row[]; total: number } {
		const text = find.toLowerCase();
		const items = all.filter((r) =>
			`${r.key} ${r.value} ${r.description}`.toLowerCase().includes(text)
		);
		return { items, total: items.length };
	}
	const cols: Col<Row>[] = [
		{ id: 'key', name: 'Option', cell: key, sort: (r) => r.key },
		{ id: 'value', name: 'Value', cell: value, sort: (r) => r.value },
		{
			id: 'from',
			name: 'Set in',
			text: (r) => (r.from === 'default' ? 'As shipped' : r.from),
			sort: (r) => r.from,
			minor: true
		}
	];
</script>

{#snippet key(r: Row)}<code>{r.key}</code><small>{r.description}</small>{/snippet}
{#snippet value(r: Row)}
	<code>{r.value || 'empty'}</code>
	{#if r.value !== r.default}<small>As shipped: {r.default || 'empty'}</small>{/if}
{/snippet}

<Listing
	title="Options in force"
	ask={found}
	{cols}
	key={(r) => r.key}
	order="key"
	nothing={`No option has "${find}" in it.`}
>
	{#snippet filters()}
		<Find label="Find an option" bind:value={find} />
		<span>To change one, run <code>flo config edit</code> on the server.</span>
	{/snippet}
</Listing>

<style>
	small {
		display: block;
		max-width: 70ch;
		color: var(--ink-muted);
	}
	code {
		font-size: 12.5px;
		overflow-wrap: anywhere;
	}
	span {
		color: var(--ink-secondary);
		font-size: 13px;
	}
</style>
