<script lang="ts">
	/** Two hosts: what they sent each other, by the hour. Host pairs keep that longer than the flow records are kept. */
	import { chart, useAnswer } from '#lib/ask/ask.ts';
	import FlowChart from '#lib/charts/FlowChart.svelte';
	import Readout from '#lib/charts/Readout.svelte';
	import { seriesOf } from '#lib/charts/series.ts';
	import ChartPanel from '#lib/explore/ChartPanel.svelte';
	import { measure } from '#lib/explore/choices.ts';
	import { phone } from '#lib/explore/screen.ts';
	import { gapWords } from '#lib/frame/states.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { ofSeries } from '#lib/table/numbers.ts';
	import { HOUR } from '#lib/time.ts';

	const TITLE = 'The two hosts by the hour';
	const question = $derived(
		chart(
			{
				kind: 'series',
				group_by: ['app'],
				limit: 9,
				measure: measure(),
				step: HOUR / 1000,
				direction: 'both'
			},
			'app'
		)
	);
	const hours = useAnswer(() => question);
	let at = $state<number | null>(null);
	let over = $state<string | null>(null);
</script>

<ChartPanel
	title={TITLE}
	note="Out is what the chosen host sent"
	height={phone.current ? 340 : 360}
	ask={hours}
	{question}
	empty={(a) => a.rows.length === 0}
	table={(a) => ofSeries(seriesOf(a))}
>
	{#snippet children(a)}
		{const series = $derived(seriesOf(a))}
		<Readout {series} {at} mode="both" bind:over />
		<FlowChart
			{series}
			mode="both"
			bind:at
			bind:over
			label={TITLE}
			height={280}
			gap={gapWords(a.info)}
			onrange={(from, to) => focus.zoom({ from, to })}
		/>
	{/snippet}
</ChartPanel>
