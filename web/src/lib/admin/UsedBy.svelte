<script lang="ts">
	/** What uses a thing, each with its page. */
	import type { Schema } from '../api/client.ts';
	import { linkTo } from '../links.ts';
	let { refs, title = 'In use by' }: { refs: readonly Schema['Ref'][]; title?: string } = $props();
	const KIND: Record<string, string> = { alert_rule: 'alert rule' };
</script>

{#if refs.length > 0}
	<div>
		<b>{title}</b>
		<ul>
			{#each refs as r (`${r.kind}/${r.id}`)}
				{const href = $derived(linkTo(r))}
				<li>
					{#if href}<a {href}>{r.name}</a>{:else}{r.name}{/if}
					<small>{KIND[r.kind] ?? r.kind}</small>
				</li>
			{/each}
		</ul>
	</div>
{/if}

<style>
	ul {
		display: flex;
		flex-wrap: wrap;
		gap: 2px 14px;
		margin: 2px 0 0;
		padding: 0;
		list-style: none;
	}
	small {
		color: var(--ink-muted);
	}
</style>
