<script lang="ts">
	/** The part of a time chart that is being chosen, with its times above it. */
	import { clamp } from '../state/window.ts';
	import { period } from '../time.ts';
	import { chosen } from './labels.ts';
	import type { Series } from './series.ts';

	interface Props {
		series: Series;
		/** Its two ends, in any order. */
		from: number;
		to: number;
		x: (i: number) => number;
		x0: number;
		x1: number;
		size: number;
		top: number;
		bottom: number;
	}
	let { series, from, to, x, x0, x1, size, top, bottom }: Props = $props();
	/** Half the length of the words. */
	const half = $derived(90 * size);
	const part = $derived(chosen(series, from, to));
</script>

<text
	class="side"
	x={clamp((x(from) + x(to)) / 2, x0 + half, x1 - half)}
	y={top - 9 * size}
	text-anchor="middle"
>
	{period(part.from, part.to, { zone: false })}
</text>
<rect x={x(Math.min(from, to))} width={Math.abs(x(to) - x(from))} y={top} height={bottom - top} />

<style>
	rect {
		fill: color-mix(in srgb, var(--action) 14%, transparent);
		stroke: var(--action);
		pointer-events: none;
	}
</style>
