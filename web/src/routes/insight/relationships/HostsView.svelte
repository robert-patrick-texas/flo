<script lang="ts">
	/** The graph begins with one host. Without one the page offers the busiest, and never draws the whole network. */
	import type { Snippet } from 'svelte';
	import RankPanel from '#lib/explore/RankPanel.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import HostsPanel from './HostsPanel.svelte';

	/** They stand under the headline. */
	let { views }: { views: Snippet } = $props();
	const MOST = 20;
	const chosen = $derived(focus.picked('host'));
	const roots = $derived(chosen.slice(0, MOST));
	/** The click that opens the first host takes its list away, and the keyboard focus with it: it goes to the graph. */
	let from = false;
	$effect(() => {
		if (from && roots.length > 0) document.querySelector('h1')?.focus();
		from = roots.length === 0;
	});
</script>

{#if roots.length > 0}
	{#if chosen.length > MOST}
		<p class="t-attention cut" role="status">
			{chosen.length} hosts are chosen. The graph opens the first {MOST}, and the others only show
			as neighbors.
		</p>
	{/if}
	{#key roots.join()}<HostsPanel {roots} {views} />{/key}
{:else}
	<h1>Choose a host to begin with</h1>
	<p class="lead">
		Click one of these, or type an address or a name in the search box. The graph then opens one
		host at a time.
	</p>
	{@render views()}
	<div class="grid">
		<RankPanel title="Busiest hosts" field="near.host" name="Host" span={6} start={12} />
		<RankPanel
			title="Sent to the most hosts"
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
	.cut {
		margin: 0 0 16px;
	}
	.lead {
		margin-bottom: 20px;
	}
</style>
