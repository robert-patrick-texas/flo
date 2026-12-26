<script lang="ts">
	/** What the signs on the map mean. */
	let { gaps }: { /** A site has no data. */ gaps: boolean } = $props();
</script>

<ul>
	<li><svg viewBox="0 0 12 12" class="field"><circle cx="6" cy="6" r="4.5" /></svg>Site</li>
	<li>
		<svg viewBox="0 0 12 12"><rect x="1.5" y="1.5" width="9" height="9" rx="1" /></svg>Data center
	</li>
	<li>
		<svg viewBox="0 0 12 12">
			<path d="M6,.5l5.5,5.5l-5.5,5.5l-5.5,-5.5Z" /><circle class="eye" cx="6" cy="6" r="1.7" />
		</svg>With Internet access
	</li>
	{#if gaps}
		<li><i class="hatched"></i>No data</li>
	{/if}
</ul>

<style>
	ul {
		display: flex;
		flex-wrap: wrap;
		gap: 4px 18px;
		margin: 6px 0 0;
		padding: 0;
		list-style: none;
		font-size: 12.5px;
		color: var(--ink-secondary);
	}
	li {
		display: flex;
		align-items: center;
		gap: 6px;
	}
	i {
		width: 12px;
		height: 12px;
		border: 1px solid var(--ink-muted);
	}
	svg {
		width: 12px;
		height: 12px;
		fill: var(--ink);
	}
	.field {
		fill: var(--flow-in);
	}
	.eye {
		fill: var(--surface);
	}
</style>
