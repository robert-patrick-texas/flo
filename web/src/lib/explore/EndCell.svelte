<script lang="ts">
	/** One end of a flow: its name or address, its port if it has one, and its place. A click opens its page. */
	import type { Schema } from '../api/client.ts';
	import { toHost } from '../entity/open.ts';

	let { end, page = '/hosts' }: { end: Schema['FlowEnd']; page?: '/hosts' | '/servers' } = $props();
	const colon = $derived(end.address.includes(':'));
	/** A name says the machine: the rest of its domain is in the title. */
	const short = $derived(end.name.split('.')[0] ?? '');
	const place = $derived(end.site.id === '1' ? end.as_name || end.range.name : end.site.name);
</script>

<span class="end">
	<button
		class="quiet"
		title="{end.name ? `${end.name}, ` : ''}{end.address}. Open its page"
		onclick={() => toHost(end.address, page)}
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
		margin-left: -6px;
		/* A name that is cut is the name of another host. */
		white-space: normal;
		overflow-wrap: anywhere;
		text-align: left;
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
		/* An address can break anywhere, so without this a table takes nearly all of its width away. */
		.end {
			min-width: 92px;
		}
		.quiet {
			min-height: max(24px, var(--touch));
		}
	}
</style>
