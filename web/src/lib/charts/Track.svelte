<script lang="ts">
	/** A line against its rate, which is the end of the track: a bar, and a mark for its peak or its mean. */
	import { load } from './circuit.ts';

	interface Props {
		/** Shares of the rate. null: not known, and nothing is drawn. */
		bar: number | null;
		mark: number | null;
		/** Out. */
		stripe: boolean;
		/** The words of a track that has no numbers beside it for a screen reader. */
		label?: string;
	}
	let { bar, mark, stripe, label }: Props = $props();
	const wide = (s: number): string => `${Math.min(100, s * 100)}%`;
</script>

<span
	class="track"
	role={label ? 'img' : undefined}
	aria-label={label}
	aria-hidden={label ? undefined : 'true'}
>
	{#if bar !== null}<i class={{ stripe }} style:width={wide(bar)}></i>{/if}
	{#if mark !== null}<em class={load(mark)} style:left={wide(mark)}></em>{/if}
</span>

<style>
	.track {
		position: relative;
		display: block;
		height: 9px;
		border-radius: 2px;
		background: color-mix(in srgb, var(--ink) 8%, transparent);
	}
	i {
		--c: var(--flow-in);
		display: block;
		height: 100%;
		border-radius: 0 2px 2px 0;
		background: var(--c);
	}
	em {
		position: absolute;
		top: -3px;
		bottom: -3px;
		width: 2px;
		background: var(--ink);
	}
	em.full {
		width: 3px;
		background: var(--status-critical);
	}
</style>
