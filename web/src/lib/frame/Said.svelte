<script lang="ts">
	/** Instead of a chart: that nothing matches, that it failed, or that the role is not enough. */
	import type { Snippet } from 'svelte';
	import type { Trouble } from './states.ts';
	interface Props {
		trouble?: Trouble | undefined;
		/** For a page without traffic: what to do next. */
		nothing?: string;
		height?: number | undefined;
		again?: () => void;
		/** Below `nothing`, such as a link. */
		children?: Snippet;
	}
	let { trouble, nothing, height, again, children }: Props = $props();
</script>

<div
	class="said"
	style:min-height={height ? `${height}px` : undefined}
	role={trouble && !trouble.refused ? 'alert' : undefined}
>
	{#if trouble}
		<p class={{ bad: !trouble.refused }}>
			<b>
				{#if !trouble.refused}<span aria-hidden="true">▲&nbsp;</span>{/if}{trouble.title}
			</b>
			<span class="next">{trouble.next}</span>
		</p>
		{#if again && !trouble.refused}<button class="control" onclick={again}>Try again</button>{/if}
	{:else}
		<p>{nothing}</p>
		{@render children?.()}
	{/if}
</div>

<style>
	.said {
		display: grid;
		align-content: safe center;
		justify-items: center;
		gap: 12px;
		padding: 24px 12px;
		text-align: center;
	}
	p {
		max-width: 46ch;
		margin: 0;
		color: var(--ink-secondary);
		text-wrap: balance;
	}
	b {
		display: block;
		color: var(--ink);
		font-weight: 600;
	}
	.bad b {
		color: var(--ink-error);
	}
</style>
