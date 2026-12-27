<script lang="ts">
	/** The name of one of a matrix. It opens its page, where it has one. */
	import { linkOf } from '#lib/links.ts';

	let { of, field }: { of: { id: string; name: string; rest?: boolean }; field: string } = $props();
	const href = $derived(of.rest ? undefined : linkOf(field, of.id));
</script>

{#if href}<a {href}>{of.name}</a>{:else}{of.name}{/if}
