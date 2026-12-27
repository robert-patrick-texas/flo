<script lang="ts">
	/** How full one line was, with its bars and what they are. */
	import { fullOf } from '../dashboards/circuits.ts';
	import { barWords, type LineUse } from './use.ts';
	import UseBars from './UseBars.svelte';

	interface Props {
		use: LineUse;
		/** By its counters, and not by flows. */
		counted: boolean;
		/** The page shows a part of the line only. */
		part: boolean;
		means?: string;
	}
	let { use, counted, part, means = barWords() }: Props = $props();
	const full = $derived(fullOf(use));
</script>

<UseBars {use} />
<p>
	{#if full}<b>{full}.</b>{/if}
	{#if part}This is all of the line, and not only what is chosen.{/if}
	{means}
	{counted
		? 'The interface counted this, with its framing: the chart shows the packets alone.'
		: 'This is from flows: the line carries a little more.'}
</p>

<style>
	p {
		margin: 10px 0 0;
		color: var(--ink-muted);
		font-size: 12.5px;
		line-height: 17px;
	}
</style>
