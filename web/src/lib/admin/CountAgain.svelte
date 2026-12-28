<script lang="ts">
	/** The part of a form that says whether stored flows are counted again too. */
	import Check from '../forms/Check.svelte';
	import Field from '../forms/Field.svelte';
	import type { Again } from './again.svelte.ts';

	let { again, error }: { again: Again; error?: string | undefined } = $props();
</script>

<Check
	label="Count stored flows again too"
	bind:checked={again.on}
	help="Without it only new flows change, and older totals stay as they are."
/>
{#if again.on}<Field
		label="From"
		type="datetime-local"
		required
		bind:value={again.from}
		error={again.wrong ?? error}
	/>{/if}
