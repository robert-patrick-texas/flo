<script lang="ts">
	/**
	 * Links from a router, an interface or a site to the same thing in vakr, hirdir and sunstone. Nothing is drawn for a tool whose address
	 * no admin wrote down.
	 *
	 *     <ToolLinks of={{ kind: 'router', name: 's01-wan-r01' }} />
	 */
	import { api } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import { toolLinks, type Thing } from './tools.ts';

	let { of }: { of: Thing } = $props();
	const links = useGet(
		() => ['tool-links'],
		(signal) => api.GET('/tool-links', { signal })
	);
	const all = $derived(toolLinks(links.data, of));
</script>

{#if all.length > 0}
	<span class="tools">
		{#each all as x (x.tool)}
			<a href={x.href} target="_blank" rel="noreferrer">Open in {x.tool}</a>
		{/each}
	</span>
{/if}

<style>
	.tools {
		display: inline-flex;
		flex-wrap: wrap;
		gap: 4px 14px;
	}
	a {
		display: inline-flex;
		align-items: center;
		min-height: var(--touch);
	}
</style>
