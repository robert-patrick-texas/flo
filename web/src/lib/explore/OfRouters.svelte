<script lang="ts">
	/** Around the charts by any field: those that need a chosen router are not drawn without one, and say what to do. */
	import type { Snippet } from 'svelte';
	import { focus } from '../state/focus.svelte.ts';
	import { limitOf } from './fields.ts';

	interface Props {
		fields: readonly string[];
		children: Snippet;
		/** The choice of the field, where it stands inside the chart. */
		choice?: Snippet;
	}
	let { fields, children, choice }: Props = $props();
	const limit = $derived(limitOf(fields, focus.terms));
</script>

{#if limit === 'refused'}
	<div class="t-panel">
		{@render choice?.()}
		<p>
			Choose a router first. Without one, most of the traffic into the sites would be missing here.
		</p>
		<button class="control" onclick={() => focus.choose('role', ['wan'])}>
			Show all WAN interfaces
		</button>
	</div>
{:else}
	{#if limit === 'noted'}<p>
			Each flow stands at the router that counted it. Traffic into a site is counted where it
			enters, often in a data center.
		</p>{/if}
	{@render children()}
{/if}

<style>
	div,
	p {
		grid-column: 1 / -1;
	}
	div {
		display: grid;
		justify-items: center;
		gap: 12px;
		padding: 48px 16px;
		border-radius: min(var(--radius-small), 8px);
	}
	p {
		margin: 0;
		color: var(--ink-secondary);
		font-size: 13px;
	}
</style>
