<script lang="ts">
	/** Routers whose flows cannot be trusted as they are: what is wrong, since when, and what to do. */
	import type { Schema } from '#lib/api/client.ts';
	import Badge from '#lib/admin/Badge.svelte';
	import { numbered } from '#lib/admin/lists.ts';
	import { FAULTS } from '#lib/admin/words.ts';
	import { pageOf } from '#lib/entity/open.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import { at } from '#lib/time.ts';

	interface Props {
		rows: readonly Schema['RouterFault'][];
		nothing?: string | undefined;
	}
	let { rows, nothing = 'Every router sent what flo needs in this period.' }: Props = $props();
	type Row = Schema['RouterFault'] & { n: number };
	const cols: Col<Row>[] = [
		{ id: 'fault', name: 'Fault', cell: fault, sort: (r) => FAULTS[r.fault].name },
		{
			id: 'router',
			name: 'Router',
			text: (r) => r.router.name,
			href: (r) => pageOf(r.router),
			sort: (r) => r.router.name
		},
		{
			id: 'site',
			name: 'Site',
			text: (r) => r.site.name,
			href: (r) => pageOf(r.site),
			sort: (r) => r.site.name,
			minor: true
		},
		{
			id: 'since',
			name: 'Since',
			whole: true,
			text: (r) => at(r.since),
			sort: (r) => r.since,
			minor: true
		},
		{ id: 'detail', name: 'What, and what to do', cell: detail }
	];
</script>

{#snippet fault(r: Row)}<Badge tone={FAULTS[r.fault].tone} text={FAULTS[r.fault].name} />{/snippet}
{#snippet detail(r: Row)}{r.detail} <b>{r.next}</b>{/snippet}

<DataTable
	caption="Routers that need attention"
	{cols}
	rows={numbered(rows)}
	key={(r) => String(r.n)}
	height={420}
	{nothing}
/>

<style>
	b {
		font-weight: 600;
	}
</style>
