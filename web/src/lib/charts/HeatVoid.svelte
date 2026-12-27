<script lang="ts">
	/** A cell of a heatmap without an amount: a dot is nothing, a hatch is no data, and an empty one is none seen. */
	import { UNSEEN } from './known.ts';

	let { value, of }: { value: 0 | null | undefined; of: string } = $props();
	const says = $derived(value === undefined ? UNSEEN : value === null ? 'no data' : '0');
</script>

<span class={{ hatched: value === null, dot: value === 0 }} title="{of}: {says}">
	<span class="sr-only">{says}</span>
</span>

<style>
	span:not(.sr-only) {
		display: flex;
		align-items: center;
		justify-content: center;
		height: var(--high);
		border-radius: var(--round);
	}
	:global(.dim) span {
		opacity: 0.4;
	}
	.dot::after {
		content: '';
		padding: 1.5px;
		border-radius: 50%;
		background: var(--chart-axis);
	}
</style>
