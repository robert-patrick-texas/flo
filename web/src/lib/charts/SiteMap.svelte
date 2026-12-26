<script lang="ts">
	/**
	 * Sites and data centers. The area of a circle is its traffic. No map service: the land comes with the page. One Tab
	 * stop: the arrows go from site to site, plus and minus zoom, and Enter narrows. A drag moves a map that is zoomed in.
	 */
	import { words, type Measure } from '../format.ts';
	import { LAND } from './albers.ts';
	import { curves, labelsOf, next, spotsOf, type MapSite, type Spot } from './map.ts';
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

	const MOST_ZOOM = 6;
	let width = $state(760);
	let center = $state({ x: LAND.x + LAND.width / 2, y: LAND.y + LAND.height / 2 });
	/** The site that the keyboard is on. */
	let here = $state<string | null>(null);
	let drag = $state<{ x: number; y: number; cx: number; cy: number } | null>(null);
	let moved = false;
	let svg: SVGSVGElement;

	const w = $derived(LAND.width / zoom);
	const h = $derived(LAND.height / zoom);
	const clamp = (v: number, lo: number, hi: number): number => Math.max(lo, Math.min(hi, v));
	const x0 = $derived(clamp(center.x - w / 2, LAND.x, LAND.x + LAND.width - w));
	const y0 = $derived(clamp(center.y - h / 2, LAND.y, LAND.y + LAND.height - h));
	/** Things keep their size on the screen while the land grows. */
	const k = $derived(clamp(w / Math.max(1, width) / 1.2, 0.15, 1.9));
	const spots = $derived(spotsOf(sites, k));
	const count = $derived(Math.round((width < 520 ? 3 : names) * zoom));
	const labels = $derived(labelsOf(spots.on, count, k, picked, [x0, y0, x0 + w, y0 + h]));
	const stop = $derived(
		[here, ...picked].find((id) => spots.on.some((s) => s.id === id)) ?? spots.on[0]?.id
	);
	const drawn = $derived(curves(lines, spots.on, picked, k));
	const dim = $derived((id: string) => picked.length > 0 && !picked.includes(id));
	const nameOf = (s: MapSite): string =>
		`${s.name}${s.detail ? ` ${s.detail}` : ''}, ${words(s.value, measure)}`;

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
		else if (e.key === 'Enter' || e.key === ' ') onpick?.(s.id, s.name, e.shiftKey);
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
		if (!moved) onpick?.(s.id, s.name, e.shiftKey || e.ctrlKey || e.metaKey);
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
			if (zoom > 1) drag = { x: e.clientX, y: e.clientY, cx: x0 + w / 2, cy: y0 + h / 2 };
		}}
		onpointermove={move}
		onpointerup={() => (drag = null)}
		onpointerleave={() => (drag = null)}
	>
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
				class={['place', s.kind, { dim: dim(s.id), can: onpick }]}
				data-id={s.id}
				role="button"
				tabindex={s.id === stop ? 0 : -1}
				aria-label={nameOf(s)}
				aria-pressed={picked.includes(s.id)}
				onclick={(e) => pick(e, s)}
				onkeydown={(e) => key(e, s)}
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
<ul class="key">
	<li><svg viewBox="0 0 12 12" class="field"><circle cx="6" cy="6" r="4.5" /></svg>Site</li>
	<li>
		<svg viewBox="0 0 12 12"><rect x="1.5" y="1.5" width="9" height="9" rx="1" /></svg>Data center
	</li>
	<li>
		<svg viewBox="0 0 12 12">
			<path d="M6,.5l5.5,5.5l-5.5,5.5l-5.5,-5.5Z" /><circle class="eye" cx="6" cy="6" r="1.7" />
		</svg>With Internet access
	</li>
</ul>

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
	.off,
	.key {
		margin: 6px 0 0;
		font-size: 12.5px;
		color: var(--ink-secondary);
	}
	.key {
		display: flex;
		flex-wrap: wrap;
		gap: 4px 18px;
		padding: 0;
		list-style: none;
	}
	.key li {
		display: flex;
		align-items: center;
		gap: 6px;
	}
	.key svg {
		width: 12px;
		height: 12px;
		fill: var(--ink);
	}
	.key .field {
		fill: var(--flow-in);
	}
	.key .eye {
		fill: var(--surface);
	}
</style>
