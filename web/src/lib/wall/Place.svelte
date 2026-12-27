<script lang="ts">
	/** One panel in its place on a page of the wall. */
	import PanelView from '../dashboards/PanelView.svelte';
	import { lookOf } from '../dashboards/looks.ts';
	import { magnified, widened, type Box } from './layout.ts';
	import MapPanel from './MapPanel.svelte';

	let { box }: { box: Box } = $props();
	const panel = $derived(widened(box));
	const look = $derived(lookOf(panel));
	/** The words beside a circuit can take three lines, and CircuitPanel counts with two. */
	const high = $derived(look?.id === 'circuits' ? box.h * 0.93 : box.h);
	/** The key of a time chart then takes a second line. */
	const NARROW = 700;
</script>

<div
	class={['place', { narrow: box.w < NARROW }]}
	data-panel={panel.id}
	style:--larger={magnified(box)}
	style:left="{box.x}px"
	style:top="{box.y}px"
	style:width="{box.w}px"
	style:height="{box.h}px"
>
	{#if look?.id === 'map'}<MapPanel {box} {look} />
	{:else}<PanelView {panel} height={high} />{/if}
</div>

<style>
	.place {
		position: absolute;
		display: grid;
		grid-template: minmax(0, 1fr) / minmax(0, 1fr);
	}
	.place > :global(.panel) {
		grid-column: 1;
		min-height: 0;
		overflow: hidden;
	}
	/* What stands there instead of a chart fits its place, also that of a number. */
	.place :global(:is(.said, .waiting)) {
		flex: 1;
		min-height: 0 !important;
		padding-block: 0;
		overflow: hidden;
	}
	/* Nobody scrolls a wall. */
	.place > :global(.panel > .body) {
		min-height: 0;
		overflow: hidden;
		zoom: var(--larger);
	}
	.narrow :global(.readout) {
		flex-wrap: wrap;
	}
	/* Nobody clicks it either: no table, no menu, no link, and no "Try again", for the wall tries again by itself. */
	.place :global(:is(.tools, .open, .said .control)) {
		display: none;
	}
</style>
