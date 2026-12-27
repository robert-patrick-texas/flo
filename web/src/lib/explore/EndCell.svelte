<script lang="ts">
	/** One end of a flow: its name or address, its port if it has one, and its place. A click opens the address. */
	import type { Schema } from '../api/client.ts';
	import { toAddress } from './records.ts';

	let { end }: { end: Schema['FlowEnd'] } = $props();
	const colon = $derived(end.address.includes(':'));
	/** A name says the machine: the rest of its domain is in the title. */
	const short = $derived(end.name.split('.')[0] ?? '');
	const place = $derived(end.site.id === '1' ? end.as_name || end.range.name : end.site.name);
</script>

<span class="end">
	<button
		class="quiet"
		title="{end.name ? `${end.name}, ` : ''}{end.address}. Show this address"
		onclick={() => toAddress(end.address)}
	>
		{short || end.address}
	</button>
	<small>
		{short ? end.address : ''}{#if end.port}<b>{colon ? ' port ' : ':'}{end.port}</b>{/if}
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
	b {
		font-weight: 400;
	}
	@media (max-width: 760px) {
		.quiet {
			min-height: max(24px, var(--touch));
		}
	}
</style>
