<script lang="ts">
	/**
	 * Who talks to what: the color is the application, the width is the rate. Tab goes from name to name, the right and left
	 * arrows follow the streams of a name, and Enter narrows to it or to the stream.
	 */
	import { amount, words, type Measure } from '../format.ts';
	import { clamp } from '../state/window.ts';
	import { brief } from './brief.ts';
	import { textWidth } from './labels.ts';
	import { fill, REST, shorts } from './series.ts';
	import { layout, type Flows, type Link, type Node } from './sankey.ts';

	interface Props {
		flows: Flows;
		heads: readonly string[];
		label: string;
		measure?: Measure;
		height?: number;
		/** Items such as "1:106": the column and the value. */
		picked?: readonly string[];
		/** One item for a name, and two for a stream. */
		onpick?: (ids: string[]) => void;
	}
	let {
		flows,
		heads,
		label,
		measure = 'bits_per_second',
		height = 420,
		picked = [],
		onpick
	}: Props = $props();

	const BAR = 10;
	let width = $state(800);
	let over = $state<string | null>(null);
	/** The stream that the arrow keys, or the pointer, are on. */
	let stream = $state<Link | null>(null);
	const small = $derived(width < 560);
	const last = $derived(flows.cols.length - 1);
	/** What an amount, and the space around it, take beside a name. */
	const AMOUNT = 84;
	/** The names at the left get what the longest one needs, as long as the streams keep most of the width. */
	const left = $derived.by(() => {
		if (last === 1) return small ? 92 : 186;
		const longest = Math.max(...(flows.cols[0] ?? []).map((n) => textWidth(n.name, 12.5)));
		return clamp(longest + AMOUNT, 134, clamp(width * 0.24, 134, 240));
	});
	const right = $derived(small ? 106 : clamp(width * 0.2, 172, 260));
	const xs = $derived(
		flows.cols.map((_, k) => {
			const room = width - left - right - BAR;
			return left + (k === last ? room : k === 0 ? 0 : (room * k * 0.94) / Math.max(1, last));
		})
	);
	const drawn = $derived(
		layout(flows, { x: xs, bar: BAR, top: 24, height: height - 34, least: small ? 13 : 15 })
	);
	const focus = $derived(over !== null ? [over] : picked);
	const lit = $derived((l: Link): boolean =>
		stream
			? l.from === stream.from && l.to === stream.to
			: focus.length === 0 || focus.includes(l.from) || focus.includes(l.to)
	);
	const nameOf = $derived((id: string) => drawn.nodes.find((n) => n.id === id)?.name ?? '');
	const say = $derived(
		stream
			? `${nameOf(stream.from)} to ${nameOf(stream.to)}: ${words(stream.value, measure)}. Enter narrows to it.`
			: ''
	);
	/** What a cut left over is no value to narrow to: a stream of it narrows to its other end. */
	const real = (ids: string[]): string[] => ids.filter((id) => !id.endsWith(`:${REST}`));
	function pick(...ids: string[]): void {
		if (real(ids).length > 0) onpick?.(real(ids));
	}
	function key(e: KeyboardEvent, n: Node): void {
		const own = drawn.links
			.filter((l) => l.from === n.id || l.to === n.id)
			.sort((a, b) => b.value - a.value);
		const by = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
		if (by !== undefined && own.length > 0) {
			const at = own.findIndex((l) => l.from === stream?.from && l.to === stream.to);
			stream =
				own[at < 0 ? (by > 0 ? 0 : own.length - 1) : (at + by + own.length) % own.length] ?? null;
		} else if (e.key === 'Enter' || e.key === ' ')
			pick(...(stream ? [stream.from, stream.to] : [n.id]));
		else if (e.key === 'Escape' && stream) stream = null;
		else return;
		e.preventDefault();
	}
	const end = $derived((k: number) => k === 0);
	/** Up to the edge of the panel, or to the next column. */
	const EDGE = 10;
	const room = $derived((n: Node): number =>
		n.col === 0
			? left - 9 + EDGE
			: n.col === last
				? right - 19 + EDGE + BAR
				: (xs[n.col + 1] ?? 0) - n.x - 19 - EDGE
	);
	/** The fewest letters of a name that still say which one it is. */
	const LEAST = 5;
	/**
	 * Writes a name and its amount, and cuts the name until both fit: never to that of another one in its column. Only the browser
	 * knows how wide its letters are.
	 */
	const written = (n: Node, value: string) => (el: SVGTextElement) => {
		const [first, second] = el.children;
		if (!first || !second) return;
		first.textContent = n.name;
		second.textContent = value;
		const long = (): boolean => el.getComputedTextLength() > room(n);
		if (!long()) return;
		const column = flows.cols[n.col] ?? [];
		const all = column.map((i) => i.name);
		const names = small ? shorts(all) : all;
		const at = column.findIndex((i) => i.id === n.id);
		const name = names[at] ?? n.name;
		first.textContent = name;
		for (let most = name.length - 2; most >= LEAST && long(); most--)
			first.textContent = brief(names, most)[at] ?? name;
	};
</script>

<div class="wrap" bind:clientWidth={width} style:height="{height}px">
	<svg {width} {height} role="group" aria-label={label}>
		{#each heads as h, k (h)}
			<text
				class="head"
				x={k === 0 ? (xs[0] ?? 0) - 9 : (xs[k] ?? 0) + (k === last ? 19 : 0)}
				y="11"
				text-anchor={end(k) ? 'end' : 'start'}
			>
				{h}
			</text>
		{/each}
		{#each drawn.links as l (l.from + l.to)}
			<!-- The keyboard reaches a stream from the names at its ends. -->
			<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
			<path
				class={['link', { dim: !lit(l), on: stream !== null && lit(l), can: onpick }]}
				d={l.d}
				style:fill={fill(l.slot)}
				onclick={() => pick(l.from, l.to)}
			>
				<title>{nameOf(l.from)} to {nameOf(l.to)}: {words(l.value, measure)}</title>
			</path>
		{/each}
		{#each drawn.nodes as n (n.id)}
			{const a = $derived(amount(n.value, measure))}
			{const middle = $derived(n.y + n.h / 2)}
			{const value = $derived(`${a.n}${small ? (a.u[0] ?? '') : ' ' + a.u}`)}
			<g
				class={['node', { can: onpick && n.key !== REST }]}
				role="button"
				tabindex="0"
				aria-pressed={picked.includes(n.id)}
				aria-disabled={n.key === REST ? true : undefined}
				onpointerenter={() => (over = n.id)}
				onpointerleave={() => (over = null)}
				onfocus={() => (over = n.id)}
				onblur={() => ((over = null), (stream = null))}
				onclick={() => pick(n.id)}
				onkeydown={(e) => key(e, n)}
			>
				<!-- The whole name, for the pointer and for a screen reader: the one on show can be cut. -->
				<title>{n.name} {words(n.value, measure)}</title>
				<rect
					class="bar"
					x={n.x}
					y={n.y}
					width={BAR}
					height={Math.max(1.5, n.h)}
					rx="1.5"
					style:fill={n.slot === undefined ? 'var(--ink)' : fill(n.slot)}
				/>
				<text
					{@attach written(n, value)}
					aria-hidden="true"
					x={end(n.col) ? n.x - 9 : n.x + 19}
					y={middle}
					dy=".35em"
					text-anchor={end(n.col) ? 'end' : 'start'}
				>
					<tspan></tspan>&#32;<tspan class="v" dx="2"></tspan>
				</text>
				<rect
					class="hit"
					x={end(n.col) ? 0 : n.x}
					y={middle - Math.max(8, n.h / 2)}
					width={end(n.col) ? left + BAR : n.col === last ? right : 150}
					height={Math.max(16, n.h)}
				/>
			</g>
		{/each}
	</svg>
	<p role="status">{say}</p>
</div>

<style>
	.wrap {
		position: relative;
	}
	svg {
		position: absolute;
		inset: 0;
		display: block;
		overflow: visible;
	}
	/* What the arrow keys are on, over the heads of the columns. */
	p {
		position: absolute;
		top: -6px;
		left: 50%;
		width: max-content;
		max-width: 100%;
		margin: 0;
		translate: -50%;
		background: var(--surface);
		font-size: 12.5px;
	}
	p:not(:empty) {
		padding: 2px 8px;
		border: 1px solid var(--edge-control);
		border-radius: var(--corner);
	}
	text {
		fill: var(--ink);
		font-size: 12.5px;
		font-weight: 600;
		paint-order: stroke;
		stroke: var(--surface);
		stroke-width: 3.5px;
		stroke-linejoin: round;
	}
	.head {
		fill: var(--ink-muted);
		font-weight: 400;
		font-size: 12px;
	}
	.v {
		fill: var(--ink-secondary);
		font-weight: 400;
		font-variant-numeric: tabular-nums;
	}
	.link {
		opacity: 0.4;
		transition: opacity 160ms var(--ease);
	}
	.link:hover,
	.link.on {
		opacity: 0.75;
	}
	.link.dim {
		opacity: 0.08;
	}
	.hit {
		fill: transparent;
	}
	.can {
		cursor: pointer;
	}
	.node:focus-visible {
		outline: none;
	}
	.node:focus-visible .bar {
		stroke: var(--focus-ring);
		stroke-width: 3px;
	}
	.node:focus-visible text {
		text-decoration: underline;
	}
</style>
