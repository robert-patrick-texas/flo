<script lang="ts">
	/**
	 * Keeps every open page honest about the demo. When an admin turns it on or off, the page is loaded again: what stands on it belongs to
	 * the other network. The API then sends "settings" (ask/live.ts), so the page asks all its questions again, and this one too.
	 *
	 * The header says that the network is made up. A page without a header, such as a wall display, says it at the top: its corners are full.
	 * There it is as large as the wall.
	 */
	import { api } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import { session } from '../state/session.svelte.ts';
	import { unitOf } from '../wall/layout.ts';

	let { framed }: { framed: boolean } = $props();
	let w = $state(0);
	let h = $state(0);
	const version = useGet(
		() => ['version'],
		(signal) => api.GET('/version', { signal })
	);
	const shown = $derived(session.version?.demo ?? false);
	$effect(() => {
		if (version.data && session.version && version.data.demo !== shown) location.reload();
	});
</script>

<svelte:window bind:innerWidth={w} bind:innerHeight={h} />
{#if shown && !framed}<p style:zoom={unitOf({ w, h })}>Demo network</p>{/if}

<style>
	p {
		position: fixed;
		z-index: 40;
		top: 3px;
		left: 50%;
		translate: -50% 0;
		margin: 0;
		padding: 0 10px;
		border-radius: 4px;
		background: var(--fill-attention);
		color: var(--ink-attention);
		font-size: 14px;
		font-weight: 600;
	}
</style>
