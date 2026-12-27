<script lang="ts">
	/** Inbound and Outbound of the header change nothing here, and a person who pressed one must know it. */
	import { focus } from '#lib/state/focus.svelte.ts';

	let { what }: { what: string } = $props();
	const WAYS: Record<string, string> = { in: 'Inbound', out: 'Outbound' };
	const way = $derived(WAYS[focus.view.direction]);
</script>

{#if way}<b>The {what} shows both ways, and not {way} alone.</b>{/if}
