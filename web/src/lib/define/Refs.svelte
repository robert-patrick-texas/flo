<script lang="ts">
	/** Names of things, each one a link to its page. */
	import type { Schema } from '../api/client.ts';
	import { linkTo } from '../links.ts';
	let { refs, most = 5 }: { refs: readonly Schema['Ref'][]; most?: number } = $props();
</script>

{#each refs.slice(0, most) as r, i (`${r.kind}:${r.id}`)}
	{const href = $derived(linkTo(r))}{i > 0 ? ', ' : ''}{#if href}<a {href}>
			{r.name}
		</a>{:else}{r.name}{/if}{/each}{#if refs.length > most}&nbsp;and {refs.length - most} more{/if}
