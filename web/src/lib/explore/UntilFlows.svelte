<script lang="ts">
	/** Around a page of charts: until the first flow comes, a page of empty ones would not say what to do. */
	import { page } from '$app/state';
	import type { Snippet } from 'svelte';
	import { useStatus } from '../ask/ask.ts';
	import { hasFlows } from '../frame/states.ts';
	import { rooted } from '../root.ts';
	import { session } from '../state/session.svelte.ts';

	let { children }: { children: Snippet } = $props();
	const status = useStatus();
	const none = $derived(page.data.flows && status.data && !hasFlows(status.data.newest));
</script>

<svelte:head>
	{#if none}<title>No flows yet · flo</title>{/if}
</svelte:head>
{#if none}
	<main>
		<h1>No router sends flows yet</h1>
		<div class="t-panel">
			<p>
				The charts begin with the first flow. An admin adds the routers, and tells them to send to
				flo.
			</p>
			{#if session.may('admin')}<a class="control" href={rooted('/welcome')}>Open Welcome</a>{/if}
		</div>
	</main>
{:else}{@render children()}{/if}

<style>
	h1 {
		margin-bottom: 20px;
	}
	div {
		display: grid;
		justify-items: center;
		gap: 12px;
		padding: 64px 16px;
		border-radius: min(var(--radius-small), 8px);
	}
	p {
		margin: 0;
		color: var(--ink-secondary);
	}
	a {
		text-decoration: none;
	}
</style>
