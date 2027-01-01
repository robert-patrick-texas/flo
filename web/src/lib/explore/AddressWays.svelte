<script lang="ts">
	/** The ways to an address, where it is outside. The card of the address asks the same, so this costs no question. */
	import { useAddress } from './address.ts';
	import WaysPanel from './WaysPanel.svelte';

	let { address }: { address: string } = $props();
	const known = useAddress(() => address);
</script>

{#if known.data?.scope === 'internet'}<WaysPanel outside={address} />{/if}
