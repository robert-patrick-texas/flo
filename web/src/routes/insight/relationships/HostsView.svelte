<script lang="ts">
	/** The graph begins with one host. Without one the page offers the busiest, and never draws the whole network. */
	import RankPanel from '#lib/explore/RankPanel.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import HostsPanel from './HostsPanel.svelte';

	const roots = $derived(focus.picked('host').slice(0, 20));
</script>

{#if roots.length > 0}
	{#key roots.join()}<HostsPanel {roots} />{/key}
{:else}
	<h1>Choose a host to begin with</h1>
	<p class="lead">
		Click one of these, or type an address or a name in the search box. The graph then opens one
		host at a time.
	</p>
	<div class="grid">
		<RankPanel title="Busiest hosts" field="near.host" name="Host" span={6} start={12} />
		<RankPanel
			title="Talk to the most hosts"
			field="near.host"
			name="Host"
			span={6}
			start={12}
			of="hosts"
			direction="out"
			order="out"
		/>
	</div>
{/if}

<style>
	.lead {
		margin-bottom: 20px;
	}
</style>
