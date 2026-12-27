<script lang="ts">
	/** Traffic over time, by application or by anything else, with the figures of one moment above it. */
	import { chart, useAnswer } from '../ask/ask.ts';
	import FlowChart from '../charts/FlowChart.svelte';
	import Readout from '../charts/Readout.svelte';
	import { seriesOf } from '../charts/series.ts';
	import { gapWords } from '../frame/states.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { ofSeries } from '../table/numbers.ts';
	import ChartPanel from './ChartPanel.svelte';
	import { byApp, measure } from './choices.ts';
	import { worded, type FieldOf } from './fields.ts';
	import { pickOf } from './pick.ts';
	import { finger, phone } from './screen.ts';

	interface Props {
		by?: FieldOf;
		span?: number;
		/** The height of the picture on a desk. */
		height?: number;
		full?: string;
	}
	let { by, span = 9, height = 392, full }: Props = $props();
	const field = $derived(by?.id ?? 'app');
	const title = $derived(`Traffic by ${(by?.name ?? 'application').toLowerCase()}`);
	const question = $derived(
		field === 'app'
			? byApp()
			: chart({ kind: 'series', group_by: [field], limit: 9, measure: measure() }, field)
	);
	const traffic = useAnswer(() => question);
	const split = $derived(focus.option('split') === '1');
	const mode = $derived(focus.view.direction);
	const pick = $derived(pickOf(field));
	let at = $state<number | null>(null);
	let over = $state<string | null>(null);
</script>

<ChartPanel
	{title}
	hint={finger.current ? 'Touch it to read a moment' : 'Drag across to zoom in'}
	{span}
	height={phone.current ? 360 : height + 68}
	ask={traffic}
	{question}
	empty={(a) => a.rows.length === 0}
	table={(a) => ofSeries(seriesOf(worded(a)))}
	{...full ? { full } : {}}
>
	{#snippet tools()}
		{#if mode === 'both'}
			<span class="seg small" role="group" aria-label="How to draw it">
				<button aria-pressed={!split} onclick={() => focus.setOption('split', null)}>
					Mirrored
				</button>
				<button aria-pressed={split} onclick={() => focus.setOption('split', '1')}>
					Two charts
				</button>
			</span>
		{/if}
	{/snippet}
	{#snippet children(a)}
		{const series = $derived(seriesOf(worded(a)))}
		<Readout {series} {at} {mode} bind:over picked={focus.picked(field)} onpick={pick} />
		<FlowChart
			{series}
			{mode}
			{split}
			bind:at
			bind:over
			label={title}
			height={phone.current ? 300 : height}
			gap={gapWords(a.info)}
			picked={focus.picked(field)}
			onpick={pick}
			onrange={(from, to) => focus.zoom({ from, to })}
		/>
	{/snippet}
</ChartPanel>

<style>
	/* A phone has no room for a choice of how to draw. */
	@media (max-width: 760px) {
		.seg {
			display: none;
		}
	}
</style>
