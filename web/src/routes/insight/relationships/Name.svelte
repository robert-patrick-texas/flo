<script lang="ts">
	/** The name of one of a matrix. It opens its page, where it has one. */
	import { pageAt } from '#lib/entity/open.ts';

	let { of, field }: { of: { id: string; name: string; rest?: boolean }; field: string } = $props();
	const href = $derived(of.rest ? undefined : pageAt(field, of.id));
</script>

{#if href}<a {href}>{of.name}</a>{:else}{of.name}{/if}
