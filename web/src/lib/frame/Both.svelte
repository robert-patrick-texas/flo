<script lang="ts">
	/** Says below a list of hosts, sites or servers that its rows add up to more than the total: `both_ends` in its answer (contract/query.md). */
	let { of }: { of: { both_ends?: boolean } | undefined } = $props();
</script>

{#if of?.both_ends}<p>
		Each with all of its own traffic. What two of them exchange is in both rows.
	</p>{/if}

<style>
	p {
		margin: 8px 0 0;
		color: var(--ink-muted);
		font-size: 12px;
		line-height: 16px;
	}
</style>
