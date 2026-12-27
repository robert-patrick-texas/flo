<script lang="ts">
	/** Traffic over time with its key, as high as the panel has room. */
	import type { Answer } from '../ask/ask.ts';
	import FlowChart from '../charts/FlowChart.svelte';
	import Readout from '../charts/Readout.svelte';
	import { seriesOf } from '../charts/series.ts';
	import { gapWords } from '../frame/states.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { pickField, type Panel } from './looks.ts';

	let { answer, panel }: { answer: Answer; panel: Panel } = $props();
	/** Less than this has no room for two directions and an axis. */
	const LEAST = 140;
	let at = $state<number | null>(null);
	let over = $state<string | null>(null);
	let room = $state(0);
	const series = $derived(seriesOf(answer));
	/** A panel with its own selection has its own direction and time too. */
	const own = $derived(panel.own_focus === true);
	const mode = $derived(own ? (panel.query?.direction ?? 'both') : focus.view.direction);
	const zoom = (from: number, to: number): void => focus.zoom({ from, to });
	const field = $derived(pickField(answer.columns[0] ?? 'conversation'));
	const picked = $derived(field ? focus.picked(field) : []);
	const pick = $derived(
		field
			? (id: string, name: string, add: boolean): void => focus.toggle(field, id, name, add)
			: undefined
	);
</script>

<Readout {series} {at} {mode} bind:over {picked} {...pick ? { onpick: pick } : {}} />
<div class="room" bind:clientHeight={room}>
	{#if room > 0}
		<FlowChart
			{series}
			{mode}
			split={panel.options?.['split'] === true}
			bind:at
			bind:over
			label={panel.title}
			height={Math.max(LEAST, room)}
			gap={gapWords(answer.info)}
			{picked}
			{...pick ? { onpick: pick } : {}}
			{...own ? {} : { onrange: zoom }}
		/>
	{/if}
</div>

<style>
	.room {
		flex: 1 1 0;
		min-height: 140px;
		overflow: hidden;
	}
	@media (max-width: 1080px) {
		.room {
			flex-basis: 260px;
		}
	}
</style>
