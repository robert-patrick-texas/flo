<script lang="ts">
	/** Gray bars where the rows will be. After two seconds it says what takes so long. */
	interface Props {
		height?: number | undefined;
		rows?: number;
		/** "14 days of records" */
		reading?: string;
	}
	let { height, rows = 6, reading = 'the records' }: Props = $props();
	const LATE = 2000;
	let late = $state(false);
	$effect(() => {
		const timer = setTimeout(() => (late = true), LATE);
		return () => clearTimeout(timer);
	});
</script>

<div class="waiting" style:min-height={height ? `${height}px` : undefined} role="status">
	<span class="sr-only">Loading</span>
	{#each Array.from({ length: rows }, (_, i) => i) as i (i)}<i style:width="{92 - ((i * 37) % 60)}%"
		></i>{/each}
	{#if late}<p>Still reading {reading}</p>{/if}
</div>

<style>
	.waiting {
		display: grid;
		align-content: start;
		gap: 15px;
		padding-top: 8px;
	}
	i {
		display: block;
		height: 12px;
		border-radius: 3px;
		background: var(--tint);
	}
	p {
		margin: 0;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
</style>
