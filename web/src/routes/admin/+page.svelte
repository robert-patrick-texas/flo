<script lang="ts">
	/** Collector health. It answers one question first: is every router still sending? */
	import { useQueryClient } from '@tanstack/svelte-query';
	import { api } from '#lib/api/client.ts';
	import { useGet, useStatus } from '#lib/ask/ask.ts';
	import CollectorPanel from '#lib/admin/CollectorPanel.svelte';
	import Filter from '#lib/admin/Filter.svelte';
	import { onChange } from '#lib/admin/follow.svelte.ts';
	import { MOST, useNoRole, usePages } from '#lib/admin/lists.ts';
	import RouterHealth from '#lib/admin/RouterHealth.svelte';
	import Tiles from '#lib/admin/Tiles.svelte';
	import Title from '#lib/admin/Title.svelte';
	import { shareIn } from '#lib/admin/words.ts';
	import { count, words } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import Said from '#lib/frame/Said.svelte';
	import { troubleOf } from '#lib/frame/states.ts';
	import Waiting from '#lib/frame/Waiting.svelte';
	import { rooted } from '#lib/root.ts';
	import { MINUTE } from '#lib/time.ts';

	const status = useStatus();
	const collectors = useGet(
		() => ['collectors'],
		(signal) => api.GET('/collectors', { signal })
	);
	const routers = usePages(
		() => ['routers', 'health'],
		(page, signal) => api.GET('/routers', { params: { query: page }, signal })
	);
	/** When the routers do not fit in the first page, those with a fault are asked for by themselves: they stand on top. */
	const troubled = useGet(
		() => ['routers', 'trouble'],
		(signal) => api.GET('/routers', { params: { query: { trouble: true, limit: MOST } }, signal }),
		() => routers.hasNextPage
	);
	const rows = $derived.by(() => {
		const all = routers.data?.items ?? [];
		if (!routers.hasNextPage) return all;
		const first = troubled.data?.items ?? [];
		const ids = new Set(first.map((r) => r.id));
		return [...first, ...all.filter((r) => !ids.has(r.id))];
	});
	const quality = useGet(
		() => ['quality', 'day'],
		(signal) => api.GET('/quality', { params: { query: { last: '24h' } }, signal })
	);
	const noRole = useNoRole();

	/** No event of the server says that a router went silent, and none comes at all when the collector stopped. */
	const client = useQueryClient();
	const BLOCKS = ['collectors', 'routers', 'quality'];
	const again = (...names: string[]): void => {
		if (document.hidden) return;
		for (const name of names) void client.invalidateQueries({ queryKey: [name] });
	};
	$effect(() => {
		const timer = setInterval(() => again('status', ...BLOCKS), MINUTE);
		return () => clearInterval(timer);
	});
	// The title follows each new data. The table must not go on with the opposite until the minute is over.
	onChange(
		() => status.data && `${status.data.routers_reporting} of ${status.data.routers_expected}`,
		() => again(...BLOCKS)
	);

	const says = $derived.by(() => {
		const s = status.data;
		if (!s) return undefined;
		if (s.routers_expected === 0) return 'No router is registered yet.';
		return s.routers_reporting === s.routers_expected
			? `All ${count(s.routers_expected)} routers are sending.`
			: `${count(s.routers_reporting)} of ${count(s.routers_expected)} routers are sending.`;
	});
	/** Traffic that the collector took in, and that no range or role explains (R-23). */
	const unknown = $derived([
		...(quality.data
			? [
					{
						name: 'From addresses in no known range',
						value: shareIn(quality.data, quality.data.unknown_enterprise),
						note: 'of the traffic of the enterprise',
						href: rooted('/quality')
					}
				]
			: []),
		...(noRole.data
			? [
					{
						name: 'Interfaces with no role',
						value: count(noRole.data.total),
						note: noRole.data.items[0]
							? `the busiest has ${words(noRole.data.items[0].bytes_day, 'bytes')} a day`
							: undefined,
						href: rooted('/admin/interfaces?role=not-set')
					}
				]
			: []),
		...(status.data
			? [
					{
						name: 'Senders that wait',
						value: count(status.data.senders_waiting),
						note: 'flo counts and drops what they send',
						href: rooted('/admin/routers')
					}
				]
			: [])
	]);
	const PERIODS = [
		{ value: '24h', name: 'Last 24 hours' },
		{ value: '6h', name: 'Last 6 hours' },
		{ value: '7d', name: 'Last 7 days' },
		{ value: '30d', name: 'Last 30 days' }
	];
</script>

<Title title="Collector health" {says}>
	<Filter label="Graphs" name="last" options={PERIODS} />
</Title>
{#if status.data && status.data.faults.length > 0}
	<ul class="faults">
		{#each status.data.faults as f, i (i)}<li><span aria-hidden="true">▲</span> {f}</li>{/each}
	</ul>
{/if}
{#if collectors.error}
	<Said
		trouble={troubleOf(collectors.error)}
		height={240}
		again={() => void collectors.refetch()}
	/>
{:else if !collectors.data}<Waiting height={240} />
{:else}
	{#each collectors.data.items as c (c.id)}<CollectorPanel collector={c} />
	{:else}<Said
			nothing="No collector has reported yet. Look at flod on the server: systemctl status flod."
			height={160}
		/>
	{/each}
{/if}
<div class="unknown"><Tiles tiles={unknown} /></div>
<Panel title="Routers" note="records a second, silent ones first" ask={routers} height={320}>
	{#snippet children(list)}
		<RouterHealth routers={rows} />
		{#if routers.hasNextPage}<p>
				{#if troubled.error}<span class="bad">
						▲ Silent ones may be missing here. {troubleOf(troubled.error).title}
					</span>
				{:else if !troubled.data}Looking for silent ones among the others.
				{:else if !troubled.data.next}Each router with a fault is here.{/if}
				Only {count(rows.length)} of {count(list.total)} are here.
				<button class="control" onclick={() => void routers.fetchNextPage()}>Show more</button>
			</p>{/if}
	{/snippet}
</Panel>

<style>
	.faults {
		margin: 0 0 16px;
		padding: 0;
		color: var(--ink-error);
		list-style: none;
	}
	.unknown {
		margin-bottom: 16px;
	}
	.bad {
		color: var(--ink-error);
	}
</style>
