<script lang="ts">
	/** The ranges of an organization, or those that have none. */
	import { api } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import { count, plural } from '../format.ts';
	import Said from '../frame/Said.svelte';
	import { troubleOf } from '../frame/states.ts';
	import Waiting from '../frame/Waiting.svelte';
	import Chips from './Chips.svelte';
	interface Props {
		title: string;
		/** 0: none */
		organization: number;
		onassign?: (() => void) | undefined;
	}
	let { title, organization, onassign }: Props = $props();
	const LIMIT = 200;
	const ranges = useGet(
		() => ['ranges', 'of', organization],
		(signal) => api.GET('/ranges', { params: { query: { organization, limit: LIMIT } }, signal })
	);
	const more = $derived((ranges.data?.total ?? 0) - (ranges.data?.items.length ?? 0));
</script>

<section aria-label={title}>
	<header>
		<h3>{title}</h3>
		{#if ranges.data}<span>{plural(ranges.data.total, 'range')}</span>{/if}
		{#if onassign}<button type="button" class="quiet" onclick={onassign}>Assign more</button>{/if}
	</header>
	{#if ranges.error}
		<Said trouble={troubleOf(ranges.error)} again={() => void ranges.refetch()} />
	{:else if !ranges.data}<Waiting rows={2} reading="the ranges" />
	{:else}
		<Chips
			items={ranges.data.items.map((r) =>
				r.site.name ? `${r.prefix} at ${r.site.name}` : r.prefix
			)}
			most={8}
			what="ranges"
		/>
		{#if more > 0}<p>{count(more)} more are not shown here.</p>{/if}
	{/if}
</section>

<style>
	section {
		display: grid;
		justify-items: start;
		gap: 8px;
	}
	header {
		display: flex;
		align-items: center;
		gap: 10px;
		width: 100%;
	}
	h3 {
		margin: 0;
		font: 600 15px/20px var(--font-body);
		letter-spacing: 0;
	}
	span,
	p {
		margin: 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
	.quiet {
		margin-left: auto;
	}
</style>
