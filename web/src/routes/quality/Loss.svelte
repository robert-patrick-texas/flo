<script lang="ts">
	/** Records that got lost between a router and flo, over time. */
	import type { Schema } from '#lib/api/client.ts';
	import SmallLine from '#lib/charts/SmallLine.svelte';
	import { percent } from '#lib/format.ts';
	import { linkTo } from '#lib/links.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import { full } from '#lib/time.ts';

	let { loss }: { loss: Schema['LossGrid'] } = $props();
	type Row = Schema['LossRow'];
	const most = (r: Row): number => Math.max(0, ...r.lost.map((v) => v ?? 0));
	const when = (r: Row): string =>
		full(Date.parse(loss.start) + r.lost.indexOf(most(r)) * loss.step * 1000);
	const newest = (r: Row): string => {
		const v = r.lost.at(-1);
		return v == null ? 'not known' : percent(v);
	};
	const cols: Col<Row>[] = [
		{
			id: 'router',
			name: 'Router',
			text: (r) => r.router.name,
			href: (r) => linkTo(r.router),
			sort: (r) => r.router.name
		},
		{ id: 'line', name: 'Over time', cell: line },
		{ id: 'most', name: 'Most', text: (r) => percent(most(r)), sort: most, right: true },
		{ id: 'when', name: 'At', text: when, minor: true },
		{ id: 'now', name: 'Now', text: newest, right: true }
	];
</script>

{#snippet line(r: Row)}<SmallLine values={r.lost} width={150} height={20} />{/snippet}

<DataTable
	caption="Records lost, by router"
	{cols}
	rows={loss.routers}
	key={(r) => r.router.id}
	height={320}
	order="-most"
	nothing="No router lost a record in this period."
/>
