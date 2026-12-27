<script lang="ts">
	/** Two fields against each other. */
	import { chart, useAnswer } from '../ask/ask.ts';
	import HeatTable from '../charts/HeatTable.svelte';
	import { grid, idOf, short } from '../charts/series.ts';
	import { isRate } from '../format.ts';
	import { pageAt } from '../entity/open.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { isChosen } from '../state/terms.ts';
	import { ofGrid } from '../table/numbers.ts';
	import ChartPanel from './ChartPanel.svelte';
	import { byRow, measure } from './choices.ts';
	import { HOUR, worded, type FieldOf } from './fields.ts';
	import { narrow } from './pick.ts';

	interface Props {
		rows: FieldOf;
		cols: FieldOf;
		title?: string;
		/** Small cells, such as the hours of a week. */
		dense?: boolean;
	}
	let { rows, cols, title, dense = false }: Props = $props();
	let most = $state(12);
	const name = $derived(title ?? `${rows.name} by ${cols.name.toLowerCase()}`);
	const question = $derived.by(() => {
		const q = chart(
			{
				kind: 'cross',
				group_by: [rows.id, cols.id],
				limit: dense ? 24 : most,
				measure: measure()
			},
			rows.id
		);
		// It is about both of its fields, and keeps all values of both.
		return { ...q, selection: (q.selection ?? []).filter((t) => !isChosen(t, cols.id)) };
	});
	const cross = useAnswer(() => question);
	const page = (id: string): string | undefined =>
		rows.id.endsWith('host') ? undefined : pageAt(rows.id, id);
</script>

<ChartPanel
	title={name}
	height={dense ? 260 : 460}
	ask={cross}
	{question}
	empty={(a) => a.rows.length === 0}
	{...dense ? {} : { steps: [6, 12, 20, 40] }}
	bind:step={most}
	table={(a) => ofGrid(grid(worded(a)), rows.name, a.measure)}
>
	{#snippet children(a)}
		{const g = $derived(grid(worded(a)))}
		<HeatTable
			{dense}
			even={dense}
			byRow={!dense && byRow()}
			caption={dense && isRate(a.measure) ? 'Average rate by hour and weekday' : name}
			rowHead={rows.name}
			rows={g.rows.map((k) => ({
				id: idOf(k),
				name: k.name,
				short: short(k.name),
				href: page(k.id)
			}))}
			cols={g.cols.map((k) => ({
				id: idOf(k),
				name: k.name,
				short: short(k.name)
			}))}
			value={g.value}
			measure={a.measure}
			picked={focus.picked(cols.id)}
			{...dense
				? {}
				: {
						onpick: (r: string, c: string) =>
							narrow([
								{ field: rows.id, id: r, name: g.rows.find((k) => k.id === r)?.name ?? '' },
								...(cols.id === HOUR.id
									? []
									: [{ field: cols.id, id: c, name: g.cols.find((k) => k.id === c)?.name ?? '' }])
							])
					}}
		/>
	{/snippet}
</ChartPanel>
