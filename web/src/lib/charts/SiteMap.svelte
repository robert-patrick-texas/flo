<script lang="ts">
	/**
	 * Sites and data centers. The area of a circle is its traffic. No map service: the land comes with the page. One Tab
	 * stop: the arrows go from site to site, plus and minus zoom, and Enter narrows. A drag moves a map that is zoomed in.
	 */
	import { words, type Measure } from '../format.ts';
	import { clamp } from '../state/window.ts';
	import { LAND } from './albers.ts';
	import { UNSEEN } from './known.ts';
	import MapKey from './MapKey.svelte';
	import { curves, labelsOf, next, spotsOf, type MapSite, type Spot } from './map.ts';
	import { adds, isOff } from './pick.ts';
	import us from './us.json';

	interface Props {
		sites: readonly MapSite[];
		lines?: readonly { from: string; to: string; value: number }[];
		measure?: Measure;
		picked?: readonly string[];
		/** The most names of sites. */
		names?: number;
		/** 1 is the whole land. */
		zoom?: number;
		onpick?: (id: string, name: string, add: boolean) => void;
	}
	let {
		sites,
		lines = [],
		measure = 'bits_per_second',
		picked = [],
		names = 8,
		zoom = $bindable(1),
		onpick
	}: Props = $props();

	const id = $props.id();
	const MOST_ZOOM = 6;
	let width = $state(760);
	let center = $state({ x: LAND.x + LAND.width / 2, y: LAND.y + LAND.height / 2 });
	/** The site that the keyboard is on. */
	let here = $state<string | null>(null);
	/** The keyboard is on it now, so its name is there. */
	let on = $state(false);
	let drag = $state<{ x: number; y: number; cx: number; cy: number } | null>(null);
	let moved = false;
	let svg: SVGSVGElement;

	const w = $derived(LAND.width / zoom);
	const h = $derived(LAND.height / zoom);
	const x0 = $derived(clamp(center.x - w / 2, LAND.x, LAND.x + LAND.width - w));
	const y0 = $derived(clamp(center.y - h / 2, LAND.y, LAND.y + LAND.height - h));
	/** Things keep their size on the screen while the land grows. */
	const k = $derived(clamp(w / Math.max(1, width) / 1.2, 0.15, 1.9));
	const spots = $derived(spotsOf(sites, k));
	const count = $derived(Math.round((width < 520 ? 3 : names) * zoom));
	const labels = $derived(
		labelsOf(spots.on, count, k, picked, [x0, y0, x0 + w, y0 + h], on ? here : null)
	);
	const stop = $derived(
		[here, ...picked].find((p) => spots.on.some((s) => s.id === p)) ?? spots.on[0]?.id
	);
	const drawn = $derived(curves(lines, spots.on, picked, k));
	const nameOf = (s: MapSite): string =>
		`${s.name}${s.detail ? ` ${s.detail}` : ''}, ${s.value === undefined ? UNSEEN : words(s.value, measure)}`;

	function show(s: Spot): void {
		here = s.id;
		const near = 0.12;
		if (
			s.x < x0 + w * near ||
			s.x > x0 + w * (1 - near) ||
			s.y < y0 + h * near ||
			s.y > y0 + h * (1 - near)
		)
			center = { x: s.x, y: s.y };
		svg.querySelector<SVGElement>(`[data-id="${CSS.escape(s.id)}"]`)?.focus();
	}
	function key(e: KeyboardEvent, s: Spot): void {
		const to = next(spots.on, s, e.key);
		if (to) show(to);
		else if (e.key === 'Enter' || e.key === ' ') onpick?.(s.id, s.name, adds(e));
		else if (e.key === '+' || e.key === '=' || e.key === '-') {
			zoom = clamp(e.key === '-' ? zoom / 1.5 : zoom * 1.5, 1, MOST_ZOOM);
			center = { x: s.x, y: s.y };
		} else if (!e.key.startsWith('Arrow')) return;
		e.preventDefault();
	}
	function move(e: PointerEvent): void {
		if (!drag) return;
		const per = w / Math.max(1, width);
		const [dx, dy] = [(e.clientX - drag.x) * per, (e.clientY - drag.y) * per];
		if (Math.hypot(dx, dy) > 4 * per) moved = true;
		center = {
			x: clamp(drag.cx - dx, LAND.x + w / 2, LAND.x + LAND.width - w / 2),
			y: clamp(drag.cy - dy, LAND.y + h / 2, LAND.y + LAND.height - h / 2)
		};
	}
	function pick(e: MouseEvent, s: Spot): void {
		// The end of a drag is no click.
		if (!moved) onpick?.(s.id, s.name, adds(e));
	}
</script>

<div class="map" bind:clientWidth={width}>
	<svg
		bind:this={svg}
		class={{ far: zoom > 1 }}
		viewBox="{x0} {y0} {w} {h}"
		role="group"
		aria-label="Map of sites and data centers. Arrows go from site to site, plus and minus zoom."
		style:--k={k}
		onpointerdown={(e) => {
			moved = false;
			if (zoom > 1 && e.button === 0)
				drag = { x: e.clientX, y: e.clientY, cx: x0 + w / 2, cy: y0 + h / 2 };
		}}
		onpointermove={move}
		onpointerup={() => (drag = null)}
		onpointerleave={() => (drag = null)}
	>
		<defs>
			<pattern id="{id}-none" width="3" height="3" patternUnits="userSpaceOnUse">
				<path class="hatch" d="M0,0L3,3" />
			</pattern>
		</defs>
		<path class="land" d={us.land} />
		<path class="border" d={us.borders} />
		{#each drawn as l (l.key)}
			<path
				class={['line', { on: l.on, dim: picked.length > 0 && !l.on }]}
				d={l.d}
				stroke-width={l.wide}
			/>
		{/each}
		{#each spots.on as s (s.id)}
			<g
				class={['place', s.kind, { none: s.value === null, dim: isOff(picked, s.id), can: onpick }]}
				data-id={s.id}
				style:fill={s.value === null ? `url(#${id}-none)` : undefined}
				role="button"
				tabindex={s.id === stop ? 0 : -1}
				aria-label={nameOf(s)}
				aria-pressed={picked.includes(s.id)}
				onclick={(e) => pick(e, s)}
				onkeydown={(e) => key(e, s)}
				onfocus={(e) => ((here = s.id), (on = e.currentTarget.matches(':focus-visible')))}
				onblur={() => (on = false)}
			>
				<title>{nameOf(s)}</title>
				{#if s.kind === 'field'}
					<circle cx={s.x} cy={s.y} r={s.r} />
				{:else if s.internet}
					<path
						d="M{s.x},{s.y - s.r * 1.2}l{s.r * 1.2},{s.r * 1.2}l{-s.r * 1.2},{s.r * 1.2}l{-s.r *
							1.2},{-s.r * 1.2}Z"
					/>
					<circle class="eye" cx={s.x} cy={s.y} r={s.r * 0.36} />
				{:else}
					<rect
						x={s.x - s.r * 0.83}
						y={s.y - s.r * 0.83}
						width={s.r * 1.66}
						height={s.r * 1.66}
						rx={s.r * 0.16}
					/>
				{/if}
			</g>
		{/each}
		{#each labels as l (l.id)}
			<text class={{ strong: l.strong }} x={l.x} y={l.y} dy=".35em" text-anchor={l.anchor}>
				{l.name}
			</text>
		{/each}
	</svg>
</div>
{#if spots.off.length > 0}
	<p class="off">
		Not on the map:
		{#each spots.off.slice(0, 12) as s (s.id)}
			<button
				class="quiet"
				disabled={!onpick}
				aria-pressed={picked.includes(s.id)}
				onclick={() => onpick?.(s.id, s.name, false)}
			>
				{nameOf(s)}
			</button>
		{/each}
		{#if spots.off.length > 12}and {spots.off.length - 12} more{/if}
	</p>
{/if}
<MapKey gaps={spots.on.some((s) => s.value === null)} />

<style>
	.map svg {
		display: block;
		width: 100%;
		height: auto;
		touch-action: pan-y;
	}
	.far {
		cursor: grab;
		touch-action: none !important;
	}
	.land {
		fill: color-mix(in oklab, var(--ink) 7%, var(--surface));
	}
	.border {
		fill: none;
		stroke: var(--surface);
		stroke-width: calc(1.2px * var(--k));
	}
	.line {
		fill: none;
		stroke: var(--flow-out);
		opacity: 0.34;
		transition: opacity 160ms var(--ease);
	}
	.line.on {
		opacity: 1;
		stroke: var(--flow-in);
	}
	.line.dim {
		opacity: 0.05;
	}
	.place {
		fill: var(--ink);
		stroke: var(--surface);
		stroke-width: calc(1.4px * var(--k));
		transition: opacity 160ms var(--ease);
	}
	.place.field {
		fill: var(--flow-in);
	}
	.place.none {
		stroke: var(--ink-muted);
		stroke-width: calc(1px * var(--k));
	}
	.hatch {
		stroke: var(--ink-muted);
		stroke-width: 1px;
	}
	.place.can {
		cursor: pointer;
	}
	.place.dim {
		opacity: 0.28;
	}
	.place:focus {
		outline: none;
	}
	.place:focus-visible {
		stroke: var(--focus-ring);
		stroke-width: calc(4px * var(--k));
	}
	.place .eye {
		fill: var(--surface);
		stroke: none;
	}
	text {
		fill: var(--ink-secondary);
		font-size: calc(13px * var(--k));
		font-weight: 600;
		paint-order: stroke;
		stroke: var(--surface);
		stroke-width: calc(3.5px * var(--k));
		stroke-linejoin: round;
		pointer-events: none;
	}
	.strong {
		fill: var(--ink);
	}
	.off button {
		max-width: 100%;
		overflow-wrap: anywhere;
		text-align: left;
		white-space: normal;
	}
	.off {
		margin: 6px 0 0;
		font-size: 12.5px;
		color: var(--ink-secondary);
	}
</style>
