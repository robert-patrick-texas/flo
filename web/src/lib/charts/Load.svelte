<script lang="ts">
	/** A share of the rate of a line, with a mark when it is nearly full. */
	import { percent } from '../format.ts';
	import { load, SIGN } from './circuit.ts';
	let { share }: { share: number } = $props();
	const l = $derived(load(share));
</script>

<span class={l}>
	{#if SIGN[l]}<span aria-hidden="true">{SIGN[l]}&nbsp;</span>{/if}{percent(share)}
</span>

<style>
	.nearly {
		color: var(--ink-warning);
		font-weight: 600;
	}
	.full {
		color: var(--ink-error);
		font-weight: 600;
	}
</style>
