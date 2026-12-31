<script lang="ts">
	/** The servers of one site, asked when somebody opens it. The list has more than one page of them in all. */
	import { api } from '#lib/api/client.ts';
	import { usePages } from '#lib/admin/lists.ts';
	import More from '#lib/admin/More.svelte';
	import type { Server } from '#lib/admin/enterprise.ts';
	import Said from '#lib/frame/Said.svelte';
	import { troubleOf } from '#lib/frame/states.ts';
	import Waiting from '#lib/frame/Waiting.svelte';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import type { By, Filter, Group, Row } from './groups.ts';

	interface Props {
		group: Group;
		filter: Filter;
		cols: readonly Col<Row, By>[];
	}
	let { group, filter, cols }: Props = $props();
	const asked = usePages<Server, By>(
		() => ['enterprise-servers', 'at', group.id, filter],
		(page, signal) =>
			api.GET('/enterprise-servers', {
				params: { query: { ...page, ...filter, site: Number(group.id) } },
				signal
			}),
		'name'
	);
	const rows = $derived((asked.data?.items ?? []).map((s) => ({ ...s, at: group.id })));
</script>

{#if asked.error}
	<Said trouble={troubleOf(asked.error)} height={120} again={() => void asked.refetch()} />
{:else if !asked.data}<Waiting height={120} />
{:else}
	<DataTable
		caption="Servers: {group.name}"
		{cols}
		{rows}
		key={(r) => String(r.id)}
		nothing="No server here."
		bind:order={() => asked.by?.now ?? '', (to) => asked.by && (asked.by.now = to as By)}
		onorder={asked.data.more ? () => undefined : undefined}
	/>
	<More ask={asked} shown={rows.length} of={group.name} />
{/if}
