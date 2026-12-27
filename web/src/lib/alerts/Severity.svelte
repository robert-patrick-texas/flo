<script lang="ts">
	/** How bad an alert is: a sign and a word, and never the color alone. */
	let { of, ended = false }: { of: 'warning' | 'critical'; ended?: boolean } = $props();
</script>

<span class={[of, { ended }]}>
	<span aria-hidden="true">{ended ? '✓' : of === 'critical' ? '▲' : '●'}</span>
	{ended ? 'Ended' : of === 'critical' ? 'Critical' : 'Warning'}
</span>

<style>
	span span {
		font-size: 10px;
	}
	.warning,
	.critical {
		display: inline-flex;
		align-items: center;
		gap: 5px;
		padding: 1px 8px;
		border: 1px solid var(--edge-attention);
		border-radius: var(--corner);
		background: var(--fill-attention);
		color: var(--ink-attention);
		font-size: 12.5px;
		font-weight: 600;
		white-space: nowrap;
	}
	.critical {
		border-color: var(--edge-error);
		background: var(--fill-error);
		color: var(--ink-error);
	}
	.ended {
		border-color: var(--border);
		background: none;
		color: var(--ink-secondary);
	}
</style>
