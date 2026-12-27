<script lang="ts">
	/** A dashboard as a small drawing: where its panels stand, and what each of them is. */
	import { lookOf, type Panel } from './looks.ts';
	import { sketchOf } from './sketch.ts';

	let { panels }: { panels: readonly Panel[] } = $props();
	const s = $derived(sketchOf(panels));
</script>

<svg viewBox="0 0 {s.width} {s.height}" preserveAspectRatio="xMidYMin slice" aria-hidden="true">
	{#each s.boxes as b, i (i)}
		{const id = $derived(b.panel ? lookOf(b.panel)?.id : undefined)}
		{const x = $derived(b.x + 5)}
		{const y = $derived(b.y + 5)}
		{const w = $derived(Math.max(6, b.w - 10))}
		{const h = $derived(Math.max(6, b.h - 10))}
		<rect class="box" x={b.x} y={b.y} width={b.w} height={b.h} rx="2" />
		{#if id === 'area'}
			<path
				class="in"
				d="M{x},{y + h * 0.6}V{y + h * 0.4}Q{x + w * 0.25},{y - h * 0.1} {x + w * 0.5},{y +
					h * 0.3}T{x + w},{y + h * 0.2}V{y + h * 0.6}Z"
			/>
			<path
				class="out"
				d="M{x},{y + h * 0.64}V{y + h * 0.8}Q{x + w * 0.3},{y + h * 1.1} {x + w * 0.5},{y +
					h * 0.8}T{x + w},{y + h * 0.85}V{y + h * 0.64}Z"
			/>
		{:else if id === 'now' || id === 'whole' || id === 'count'}
			<rect class="ink" {x} y={y + 1} width={w * 0.55} height={Math.max(3, h * 0.6)} />
		{:else if id === 'sankey'}
			<path
				class="out"
				d="M{x},{y}C{x + w / 2},{y} {x + w / 2},{y + h * 0.4} {x + w},{y + h * 0.4}V{y + h}C{x +
					w / 2},{y + h} {x + w / 2},{y + h * 0.5} {x},{y + h * 0.5}Z"
			/>
		{:else if id === 'map'}
			{#each [[0.2, 0.3, 3], [0.45, 0.55, 5], [0.7, 0.35, 4], [0.85, 0.65, 2.5], [0.3, 0.75, 2.5]] as [cx = 0, cy = 0, r = 0] (cx)}
				<circle class="in" cx={x + w * cx} cy={y + h * cy} {r} />
			{/each}
		{:else if id === 'heatmap' || id === 'waffle'}
			{#each Array.from({ length: 12 }, (_, n) => n) as n (n)}
				<rect
					class={n % 5 === 0 ? 'in' : 'out'}
					x={x + ((n % 4) * w) / 4}
					y={y + (Math.floor(n / 4) * h) / 3}
					width={w / 4 - 1.5}
					height={h / 3 - 1.5}
				/>
			{/each}
		{:else}
			{#each Array.from({ length: Math.max(1, Math.floor(h / 7)) }, (_, n) => n) as n (n)}
				<rect
					class={id === 'text' ? 'ink' : 'in'}
					{x}
					y={y + n * 7}
					width={(w * 0.9) / (1 + n * 0.35)}
					height="3"
				/>
			{/each}
		{/if}
	{/each}
</svg>

<style>
	svg {
		display: block;
		width: 100%;
		height: 104px;
	}
	.box {
		fill: var(--surface);
		stroke: var(--border);
	}
	.in {
		fill: var(--flow-in);
	}
	.out {
		fill: var(--flow-out);
		opacity: 0.55;
	}
	.ink {
		fill: var(--ink-muted);
		opacity: 0.5;
	}
</style>
