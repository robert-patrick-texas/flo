<script lang="ts">
	/** Whether each source of addresses, names and routers was read when it should. */
	import type { Schema } from '#lib/api/client.ts';
	import Badge from '#lib/admin/Badge.svelte';
	import { at, IMPORTS } from '#lib/admin/words.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';

	let { rows }: { rows: readonly Schema['ImportHealth'][] } = $props();
	type Row = Schema['ImportHealth'];
	const cols: Col<Row>[] = [
		{ id: 'name', name: 'Source', text: (r) => r.name, sort: (r) => r.name },
		{ id: 'state', name: 'State', cell: state, sort: (r) => IMPORTS[r.state].name },
		{
			id: 'good',
			name: 'Last good run',
			text: (r) => at(r.last_good_at),
			sort: (r) => r.last_good_at
		},
		{ id: 'detail', name: 'Detail', text: (r) => r.detail, minor: true }
	];
</script>

{#snippet state(r: Row)}<Badge
		tone={IMPORTS[r.state].tone}
		text={IMPORTS[r.state].name}
	/>{/snippet}

<DataTable
	caption="Sources"
	{cols}
	{rows}
	key={(r) => `${r.kind} ${r.name}`}
	height={320}
	nothing="No source yet. An admin adds one under Admin, Sources."
/>
