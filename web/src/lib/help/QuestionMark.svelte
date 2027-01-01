<script lang="ts">
	/** The sign of help: a question mark in a circle. The name of its button stands beside it. */
	let { size = 19 }: { size?: number } = $props();
</script>

<span aria-hidden="true" style:--size="{size}px">?</span>

<style>
	span {
		display: grid;
		place-items: center;
		width: var(--size);
		height: var(--size);
		border: 1.7px solid currentColor;
		border-radius: 50%;
		font-size: calc(var(--size) * 0.66);
		line-height: 1;
		font-weight: 700;
	}
</style>
