<script lang="ts">
	/** An address with its name and its place. A click opens the address. */
	import type { Schema } from '#lib/api/client.ts';
	import { toAddress } from '#lib/explore/records.ts';
	import { nameOf } from './security.ts';

	let { end }: { end: Schema['FlowEnd'] } = $props();
	const place = $derived(end.site.id === '1' ? end.as_name || end.range.name : end.site.name);
</script>

<span class="end">
	<button
		class="quiet"
		title="{end.name ? `${end.name}, ` : ''}{end.address}. Show this address"
		onclick={() => toAddress(end.address)}
	>
		{nameOf(end)}
	</button>
	<small>
		{end.name ? end.address : ''}{end.port ? ` port ${end.port}` : ''}
		{place}
	</small>
</span>

<style>
	.end {
		display: grid;
		justify-items: start;
		min-width: 0;
	}
	.quiet {
		min-height: max(20px, var(--touch));
		max-width: 100%;
		margin-left: -6px;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	small {
		color: var(--ink-muted);
		font-size: 12px;
		line-height: 16px;
		overflow-wrap: anywhere;
	}
</style>
