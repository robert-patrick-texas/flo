<script lang="ts">
	/**
	 * Which data center is on the way of each site. Only the hubs know it, so it stands by itself: traffic that crosses two of
	 * them is in both, and the sum of these streams is no total (contract/query.md).
	 */
	import { chart, useAnswer } from '../ask/ask.ts';
	import Sankey from '../charts/Sankey.svelte';
	import { flowsOf } from '../charts/sankey.ts';
	import { grid } from '../charts/series.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { ofGrid } from '../table/numbers.ts';
	import ChartPanel from './ChartPanel.svelte';
	import { measure } from './choices.ts';
	import { cut } from './networks.ts';
	import { narrow } from './pick.ts';
	import { phone } from './screen.ts';

	let most = $state(20);
	const question = $derived(
		// A chosen site can be a small one, and among all others it would not be drawn.
		chart({
			kind: 'cross',
			view: 'interface',
			group_by: ['near.site', 'data_center'],
			limit: 100,
			measure: measure()
		})
	);
	const hubs = useAnswer(() => question);
	const height = $derived(phone.current ? 440 : 680);
</script>

<ChartPanel
	title="The data center on the way"
	note="What crosses two of them stands in both"
	{height}
	ask={hubs}
	{question}
	steps={[8, 12, 20, 30, 50]}
	bind:step={most}
	empty={(a) => a.rows.length === 0}
	table={(a) => ofGrid(grid(cut(a, 0, most)), 'Site', a.measure)}
>
	{#snippet children(a)}
		{const flows = $derived(flowsOf([grid(cut(a, 0, most))], 1))}
		<Sankey
			{flows}
			label="The data center on the way"
			heads={['Site', 'Data center']}
			{height}
			measure={a.measure}
			picked={focus.picked('site').map((id) => `0:${id}`)}
			onpick={(ids) => {
				// The data center on the way is no part of a selection: the one of the other end is something else.
				const id = ids.find((i) => i.startsWith('0:'))?.slice(2);
				const name = flows.cols[0]?.find((i) => i.key === id)?.name;
				if (id) narrow([{ field: 'site', id, ...(name ? { name } : {}) }]);
			}}
		/>
	{/snippet}
</ChartPanel>
