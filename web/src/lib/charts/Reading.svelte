<script lang="ts">
	/** A small chart with its name above it, and what it says at the moment that a person points at. */
	import type { Snippet } from 'svelte';

	interface Props {
		label: string;
		said: string;
		time: string;
		children: Snippet;
	}
	let { label, said, time, children }: Props = $props();
</script>

<figure>
	<figcaption>
		<b>{label}</b>
		<span>{said}</span>
		<small>{time}</small>
	</figcaption>
	{@render children()}
</figure>

<style>
	figure {
		min-width: 0;
		margin: 0;
	}
	figcaption {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: 0 10px;
		font-size: 13px;
		font-variant-numeric: tabular-nums;
	}
	b {
		font-weight: 600;
	}
	small {
		margin-left: auto;
		color: var(--ink-muted);
		font-size: 12px;
	}
</style>
