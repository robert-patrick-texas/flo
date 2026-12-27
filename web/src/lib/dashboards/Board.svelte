<script lang="ts">
	/**
	 * The panels in reading order on twelve columns. The page fills the rows from the order, so nobody stores a place
	 * (contract/openapi/dashboards.yaml). `edit` puts the handles of the editor on each panel.
	 */
	import type { Snippet } from 'svelte';
	import { MediaQuery } from 'svelte/reactivity';
	import type { Arrange } from './arrange.svelte.ts';
	import type { Panel } from './looks.ts';
	import { heightOf, STEP } from './panels.ts';
	import PanelView from './PanelView.svelte';

	interface Props {
		panels: readonly Panel[];
		/** The page with one panel alone. */
		full?: (id: string) => string;
		arrange?: Arrange;
		edit?: Snippet<[Panel, number]>;
		chosen?: string | null;
		node?: HTMLElement | undefined;
	}
	let { panels, full, arrange, edit, chosen = null, node = $bindable() }: Props = $props();
	/** The grid has fine rows, so that the handles of the editor take nothing from the panel below them. */
	const FINE = 16;
	const finger = new MediaQuery('(pointer: coarse)');
	const handles = $derived(!edit ? 0 : finger.current ? 3 : 2);
	const size = $derived((p: Panel) =>
		arrange?.size?.id === p.id ? arrange.size : { width: p.width, height: p.height }
	);
</script>

<div class="board" bind:this={node}>
	{#each panels as p, i (p.id)}
		{const s = $derived(size(p))}
		{const side = $derived(arrange?.over?.id === p.id ? arrange.over.side : '')}
		<div
			class={[
				'slot',
				side,
				{
					moving: arrange?.moving === p.id,
					chosen: chosen === p.id,
					low: s.width <= 4 && s.height <= 2
				}
			]}
			data-panel={p.id}
			style:--w={s.width}
			style:--rows={(s.height * STEP) / FINE + handles}
			style:--bar="{handles * FINE}px"
		>
			{@render edit?.(p, i)}
			<div class="view">
				<PanelView
					panel={p}
					height={heightOf(p.height)}
					finger={finger.current}
					{...full ? { full: full(p.id) } : {}}
				/>
			</div>
		</div>
	{/each}
</div>

<style>
	.board {
		display: grid;
		grid-auto-rows: 16px;
		grid-template-columns: repeat(12, minmax(0, 1fr));
		gap: 0 16px;
		margin-bottom: -16px;
	}
	.slot {
		position: relative;
		grid-column: span var(--w);
		grid-row: span var(--rows);
		display: flex;
		flex-direction: column;
		min-width: 0;
		padding-bottom: 16px;
	}
	.view {
		flex: 1;
		display: grid;
		grid-template-rows: minmax(0, 1fr);
		min-height: 0;
	}
	/* The panel fills its place. What is longer scrolls inside it. */
	.view > :global(.panel) {
		grid-column: 1;
		min-height: 0;
	}
	.view > :global(.panel > .body) {
		min-height: 0;
		overflow: hidden auto;
		/* The arrow that opens a row stands beside it, over the edge of the panel. */
		margin-right: -14px;
		padding-right: 14px;
	}
	.view :global(.body > .scroll) {
		max-height: 100% !important;
	}
	@media (min-width: 1081px) {
		/* What stands there instead of a chart fits its place too. A low panel has room for what is wrong, with the button beside it. */
		.view :global(:is(.said, .waiting)) {
			flex: 1;
			min-height: 0 !important;
			padding-block: 0;
			overflow: auto;
		}
		.low .view :global(.said) {
			grid-auto-flow: column;
			padding-inline: 0;
			text-align: left;
		}
		.low .view :global(.said .next) {
			display: none;
		}
		/* A wide map is as high as its place, and its key stays in sight. */
		.view :global(.body > .map) {
			display: flex;
			flex-direction: column;
		}
		.view :global(.body > .map > .map) {
			flex: 1 1 0;
			align-self: center;
			min-height: 0;
			max-width: 100%;
			/* The land of the map: LAND in charts/albers.ts. */
			aspect-ratio: 938 / 592;
		}
	}
	.moving {
		opacity: 0.45;
	}
	.chosen .view > :global(.panel) {
		border-color: var(--action);
		box-shadow: 0 0 0 1px var(--action);
	}
	/* Where the panel would go. */
	.before::before,
	.after::after {
		content: '';
		position: absolute;
		z-index: 3;
		top: 0;
		bottom: 16px;
		width: 4px;
		border-radius: 2px;
		background: var(--action);
	}
	.before::before {
		left: -10px;
	}
	.after::after {
		right: -10px;
	}
	@media (max-width: 1080px) {
		.board {
			grid-auto-rows: auto;
		}
		.slot {
			grid-column: span 12;
			grid-row: auto;
			/* The form covers the lower part of a small screen. */
			scroll-margin-bottom: 56vh;
		}
		.slot.low {
			grid-column: span 6;
		}
	}
	@media (max-width: 760px) {
		.view > :global(.panel > .body) {
			margin-right: -12px;
			padding-right: 12px;
		}
	}
	@media (max-width: 520px) {
		.slot.low {
			grid-column: span 12;
		}
	}
</style>
