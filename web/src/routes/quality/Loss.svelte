<script lang="ts">
	/** Records that got lost between a router and flo, over time. */
	import type { Schema } from '#lib/api/client.ts';
	import SmallLine from '#lib/charts/SmallLine.svelte';
	import { percent } from '#lib/format.ts';
	import { pageOf } from '#lib/entity/open.ts';
	import { NONE } from '#lib/frame/states.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import { full } from '#lib/time.ts';

	interface Props {
		loss: Schema['LossGrid'];
		/** What the headline says about the same period. The list alone cannot tell "none lost" from "none seen". */
		info: Schema['Info'] | undefined;
	}
	let { loss, info }: Props = $props();
	const none = $derived(
		info?.coverage.status === 'none'
			? `No data. ${NONE}`
			: info?.coverage.status === 'complete'
				? 'No router lost a record in this period.'
				: 'No lost record is known. A part of this period may have no data.'
	);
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
			href: (r) => pageOf(r.router),
			sort: (r) => r.router.name
		},
		{ id: 'line', name: 'Over time', cell: line },
		{ id: 'most', name: 'Most', text: (r) => percent(most(r)), sort: most, right: true },
		{ id: 'when', name: 'At', text: when, minor: true },
		{ id: 'now', name: 'At the end', text: newest, right: true }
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
	nothing={none}
/>
