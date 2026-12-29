<script lang="ts">
	/** The interfaces of a router, the busiest first. */
	import type { Schema } from '../api/client.ts';
	import { ROLES } from '../explore/line.ts';
	import { percent, words } from '../format.ts';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import { pageOf } from './open.ts';

	type Row = Schema['Interface'];
	let { rows }: { rows: readonly Row[] } = $props();
	const roleOf = (r: Row): string =>
		ROLES[r.role] + (r.measured === 'leaving' ? ', measured where it leaves' : '');
	const cols: Col<Row>[] = [
		{
			id: 'name',
			name: 'Interface',
			text: (r) => r.name,
			href: (r) => pageOf({ kind: 'interface', id: String(r.id) }),
			sort: (r) => r.name
		},
		{ id: 'about', name: 'Description', text: (r) => r.description, minor: true },
		{ id: 'role', name: 'Role', text: roleOf, sort: (r) => ROLES[r.role] },
		{ id: 'circuit', name: 'Circuit', text: (r) => r.circuit?.name ?? '', minor: true },
		{
			id: 'bytes',
			name: 'Came in, past day',
			text: (r) => (r.bytes_day === null ? 'not known' : words(r.bytes_day, 'bytes')),
			sort: (r) => r.bytes_day,
			right: true
		},
		{
			id: 'counted',
			name: 'Counted',
			text: (r) => (r.counted_day === null ? '' : percent(r.counted_day)),
			sort: (r) => r.counted_day,
			right: true,
			minor: true
		}
	];
</script>

<DataTable
	caption="Interfaces of this router"
	{cols}
	{rows}
	key={(r) => String(r.id)}
	order="-bytes"
	height={420}
	nothing="flo knows no interface of it yet. They come from vakr, SNMP or the router itself."
/>
