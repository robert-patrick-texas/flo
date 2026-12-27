<script lang="ts">
	/** The traffic with the Internet over time, by provider. */
	import { useAnswer } from '#lib/ask/ask.ts';
	import FlowChart from '#lib/charts/FlowChart.svelte';
	import Readout from '#lib/charts/Readout.svelte';
	import { seriesOf } from '#lib/charts/series.ts';
	import ChartPanel from '#lib/explore/ChartPanel.svelte';
	import { pickOf } from '#lib/explore/pick.ts';
	import { finger, phone } from '#lib/explore/screen.ts';
	import { gapWords } from '#lib/frame/states.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { ofSeries } from '#lib/table/numbers.ts';
	import { online, PROVIDER } from './internet.ts';

	const question = $derived(online({ kind: 'series', group_by: [PROVIDER], limit: 8 }, PROVIDER));
	const traffic = useAnswer(() => question);
	const mode = $derived(focus.view.direction);
	const pick = pickOf(PROVIDER);
	let at = $state<number | null>(null);
	let over = $state<string | null>(null);
</script>

<ChartPanel
	title="Internet traffic by provider"
	hint={finger.current ? 'Touch it to read a moment' : 'Drag across to zoom in'}
	span={8}
	height={phone.current ? 340 : 400}
	ask={traffic}
	{question}
	empty={(a) => a.rows.length === 0}
	table={(a) => ofSeries(seriesOf(a))}
>
	{#snippet children(a)}
		{const series = $derived(seriesOf(a))}
		<Readout {series} {at} {mode} bind:over picked={focus.picked(PROVIDER)} onpick={pick} />
		<FlowChart
			{series}
			{mode}
			bind:at
			bind:over
			label="Internet traffic by provider"
			height={phone.current ? 280 : 332}
			gap={gapWords(a.info)}
			picked={focus.picked(PROVIDER)}
			onpick={pick}
			onrange={(from, to) => focus.zoom({ from, to })}
		/>
	{/snippet}
</ChartPanel>
