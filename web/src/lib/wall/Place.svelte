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
	/** Many names in the key of a time chart then take two lines each. */
	const NARROW = 900;
	/** Here they have no room in one row, and a second row has no head. So each has a line, where the chart keeps enough height. */
	const LISTED = { w: 700, h: 380 };
	const listed = $derived(box.w < LISTED.w && box.h > LISTED.h);
</script>

<div
	class={['place', { listed, narrow: !listed && box.w < NARROW }]}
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
	.place :global(.waffle) {
		flex: 1; /* in the middle of its place */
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
	/* Nobody can point at a wall to read the rest of a name, so none is cut or short, and the head needs no room for a time. */
	.place :global(.readout) {
		flex-wrap: wrap;
		& :global(.t > [aria-hidden]) {
			display: none;
		}
		& :global(.t > .sr-only) {
			all: unset;
		}
		& :global(.head .t::before) {
			content: none;
		}
	}
	/* Six names and more take two lines each, so that the key stays one row. */
	.narrow :global(.readout:has(> :nth-child(8))) {
		& :global(.col) {
			grid-template: 1fr repeat(var(--rows), 19px) / fit-content(74px);
			padding-inline: 5px;
		}
		& :global(.head) {
			padding-left: 0;
		}
		& :global(.t) {
			align-self: end;
			overflow: visible; /* a column is as wide as its longest word */
			overflow-wrap: break-word;
			white-space: normal;
		}
		/* The second line begins under the first one, and not under the color. */
		& :global(.t:has(i)) {
			padding-left: 15px;
			text-indent: -15px;
		}
	}
	.listed :global(.readout) {
		flex-direction: column;
		gap: 0;
		& :global(.col) {
			grid-template: 19px / minmax(0, 220px) repeat(var(--rows), 80px);
			padding: 0;
			border-width: 0;
		}
		& :global(.col > :not(.t)) {
			justify-self: end;
		}
	}
	/* Nobody clicks it either: no table, no menu, no link, and no "Try again", for the wall tries again by itself. */
	.place :global(:is(.tools, .open, .said .control)) {
		display: none;
	}
</style>
