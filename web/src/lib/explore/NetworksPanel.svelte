<script lang="ts">
	/** Which network each application talks to: sites, data centers and providers. */
	import HeatTable from '../charts/HeatTable.svelte';
	import { grid, idOf, short } from '../charts/series.ts';
	import { pageAt } from '../entity/open.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { ofGrid } from '../table/numbers.ts';
	import ChartPanel from './ChartPanel.svelte';
	import { byRow, measure } from './choices.ts';
	import { byNetwork, cut, endOf, pickEnd, SITE } from './networks.ts';
	import { useNetworks } from './pages.svelte.ts';
	import { narrow } from './pick.ts';

	let { span = 8, full }: { span?: number; full?: string } = $props();
	let most = $state(12);
	const question = $derived(
		byNetwork({ kind: 'cross', group_by: ['app', SITE], limit: 30, measure: measure() }, 'app')
	);
	const networks = useNetworks(() => question);
	const page = (id: string): string | undefined =>
		id.startsWith(SITE) ? pageAt(SITE, endOf(id).id) : undefined;
</script>

<ChartPanel
	title="Networks by application"
	{span}
	height={420}
	ask={networks}
	{question}
	empty={(a) => a.rows.length === 0}
	steps={[6, 12, 20, 40]}
	bind:step={most}
	table={(a) => ofGrid(grid(cut(a, 1, most), 1, 0), 'Other end', a.measure)}
	{...full ? { full } : {}}
>
	{#snippet children(a)}
		{const g = $derived(grid(cut(a, 1, most), 1, 0))}
		<HeatTable
			caption="Traffic of each network by application"
			rowHead="Other end"
			rows={g.rows.map((k) => ({ id: idOf(k), name: k.name, href: page(k.id) }))}
			cols={g.cols.map((k) => ({ id: idOf(k), name: k.name, short: short(k.name) }))}
			value={g.value}
			measure={a.measure}
			byRow={byRow()}
			picked={focus.picked('app')}
			onpick={(end, app) => {
				const name = (keys: typeof g.rows, id: string) => keys.find((k) => k.id === id)?.name ?? '';
				if (focus.picked('app').includes(app)) pickEnd(end, name(g.rows, end));
				else
					narrow([
						{ ...endOf(end), name: name(g.rows, end) },
						{ field: 'app', id: app, name: name(g.cols, app) }
					]);
			}}
		/>
	{/snippet}
</ChartPanel>
