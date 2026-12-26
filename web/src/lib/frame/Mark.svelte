<script lang="ts">
	/** The mark is the product's rule: inbound above the line, outbound below it. */
	let { size = 22 }: { size?: number } = $props();
</script>

<svg width={size * 1.18} height={size} viewBox="0 0 26 22" aria-hidden="true">
	<path class="in" d="M1 10.2C5 10.2 6 2 10.5 2S15.5 7 18.5 7S22 10.2 25 10.2Z" /><path
		class="out"
		d="M1 11.8C4 11.8 5 14.5 8 14.5S12.5 20 16.5 20S21.5 11.8 25 11.8Z"
	/>
</svg>

<style>
	svg {
		display: block;
		flex: none;
	}
	.in {
		fill: currentColor;
	}
	.out {
		fill: currentColor;
		opacity: 0.5;
	}
</style>
