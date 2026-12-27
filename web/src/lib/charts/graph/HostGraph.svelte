<script lang="ts">
	/**
	 * Hosts and what they share. A click opens a host, and what is there stays in its place. The wheel zooms, and a drag moves
	 * the picture. ECharts draws on a canvas that no keyboard reaches, so the page has a list of the same hosts beside it.
	 */
	import { onMount } from 'svelte';
	import { MediaQuery } from 'svelte/reactivity';
	import { prefersReducedMotion } from 'svelte/motion';
	import type { Schema } from '../../api/client.ts';
	import type { ECharts } from './echarts.ts';
	import { fill } from '../series.ts';
	import { appsOf, linkWords, nameIn, optionOf, SHAPES, wordsOf } from './draw.ts';
	import { place, type Spot } from './place.ts';

	interface Props {
		graph: Schema['Graph'];
		label: string;
		height?: number;
		/** A click on a host, or on the neighbors that were cut. */
		onpick: (node: Schema['GraphNode']) => void;
	}
	let { graph, label, height = 620, onpick }: Props = $props();
	let el = $state<HTMLElement>();
	let chart = $state.raw<ECharts>();
	let failed = $state(false);
	let said = $state('');
	let width = $state(900);
	/** A phone has no room beside the picture, and a finger no wheel. */
	const narrow = $derived(width < 560);
	const finger = new MediaQuery('pointer: coarse');
	/** Counts the changes of the theme: the canvas has its colors in it. */
	let painted = $state(0);
	let spots: ReadonlyMap<string, Spot> = new Map();
	const dark = new MediaQuery('prefers-color-scheme: dark');

	onMount(() => {
		let gone = false;
		const size = new ResizeObserver(() => chart?.resize());
		const theme = new MutationObserver(() => painted++);
		theme.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
		void import('./echarts.ts').then(
			({ init }) => {
				if (gone || !el) return;
				const made = init(el, undefined, { renderer: 'canvas' });
				made.on('click', (e) => {
					const node = graph.nodes.find((n) => e.dataType === 'node' && n.id === e.name);
					if (node) onpick(node);
				});
				made.on('mouseover', (e) => {
					const link = e.dataType === 'edge' ? graph.links[e.dataIndex] : undefined;
					const node = e.dataType === 'node' ? graph.nodes[e.dataIndex] : undefined;
					said = link ? linkWords(link, nameIn(graph)) : node ? wordsOf(node) : '';
				});
				made.on('mouseout', () => {
					said = '';
				});
				size.observe(el);
				chart = made;
			},
			() => (failed = true)
		);
		return () => {
			gone = true;
			size.disconnect();
			theme.disconnect();
			chart?.dispose();
		};
	});
	$effect(() => {
		void [painted, dark.current];
		if (!chart || !el) return;
		const style = getComputedStyle(el);
		spots = place(graph, spots);
		chart.setOption(
			optionOf(
				graph,
				spots,
				(name) => style.getPropertyValue(name).trim(),
				prefersReducedMotion.current,
				narrow
			)
		);
	});
	const roles = $derived(
		(['client', 'server', 'both', 'unknown'] as const).filter((r) =>
			graph.nodes.some((n) => n.role === r)
		)
	);
</script>

{#if failed}
	<p>
		The picture did not load. The list has the same hosts. Open the page again to try once more.
	</p>
{:else}
	<p class="said" aria-hidden="true">
		{said ||
			(finger.current
				? 'A tap opens a host.'
				: 'A click opens a host. Drag to move the picture, and turn the wheel to zoom.')}
	</p>
	<div
		class="canvas"
		role="img"
		aria-label={label}
		style:height="{narrow ? Math.min(height, width * 1.25) : height}px"
		bind:clientWidth={width}
		bind:this={el}
	></div>
	<p class="key">
		{#each roles as r (r)}<span>
				<i aria-hidden="true">{SHAPES[r].sign}</i>
				{SHAPES[r].word}
			</span>{/each}
		<span>An arrow points to the one that answers</span>
		<span>The width is the volume</span>
	</p>
	<p class="key">
		<span>Mostly</span>
		{#each appsOf(graph) as a (a.slot)}
			<span><b style:background={fill(a.slot)}></b> {a.name}</span>
		{/each}
	</p>
{/if}

<style>
	.said {
		min-height: 20px;
		margin: 0;
		color: var(--ink-secondary);
		font-size: 13px;
	}
	.canvas {
		width: 100%;
	}
	.key {
		display: flex;
		flex-wrap: wrap;
		gap: 4px 16px;
		margin: 8px 0 0;
		color: var(--ink-secondary);
		font-size: 12px;
	}
	i {
		font-style: normal;
	}
	b {
		display: inline-block;
		width: 10px;
		height: 10px;
		border-radius: 2px;
	}
</style>
