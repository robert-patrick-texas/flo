<script lang="ts">
	/** A host of a list: its name or address, and its place. A click opens its page. */
	import type { Schema } from '../api/client.ts';
	import { toHost } from './open.ts';

	let { end, page = '/hosts' }: { end: Schema['FlowEnd']; page?: '/hosts' | '/servers' } = $props();
	const short = $derived(end.name.split('.')[0] ?? '');
	const place = $derived(end.site.id === '1' ? end.as_name || end.range.name : end.site.name);
</script>

<span>
	<button
		class="quiet"
		title="{end.name ? `${end.name}, ` : ''}{end.address}. Open its page"
		onclick={() => toHost(end.address, page)}
	>
		{short || end.address}
	</button>
	<small>{[short && end.address, place].filter(Boolean).join(', ')}</small>
</span>

<style>
	span {
		display: grid;
		justify-items: start;
		min-width: 0;
	}
	.quiet {
		min-height: max(24px, var(--touch));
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
