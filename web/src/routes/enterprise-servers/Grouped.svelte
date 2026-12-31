<script lang="ts">
	/**
	 * The list of servers in groups. When all of it is on one page, every group is open. Of a longer list each site asks for its own rows
	 * when somebody opens it, and by organization the rows come in that order, a page at a time.
	 */
	import { SvelteMap } from 'svelte/reactivity';
	import { api } from '#lib/api/client.ts';
	import { usePages } from '#lib/admin/lists.ts';
	import More from '#lib/admin/More.svelte';
	import type { Server } from '#lib/admin/enterprise.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import { distinct } from '#lib/explore/distinct.ts';
	import { count, plural } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import Said from '#lib/frame/Said.svelte';
	import { troubleOf } from '#lib/frame/states.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import { sorted } from '#lib/table/sort.ts';
	import Head from './Group.svelte';
	import {
		byOrganization,
		bySite,
		headOf,
		sizeOf,
		type By,
		type Filter,
		type Row
	} from './groups.ts';
	import SiteRows from './SiteRows.svelte';

	interface Props {
		by: 'site' | 'organization';
		filter: Filter;
		cols: readonly Col<Row, By>[];
		nothing: string;
		/** Why a site has no amount. */
		why: string;
	}
	let { by, filter, cols, nothing, why }: Props = $props();
	// The page makes this part anew for another grouping.
	// svelte-ignore state_referenced_locally
	const site = by === 'site';
	const all = usePages<Server, By>(
		() => ['enterprise-servers', by, filter],
		(page, signal) =>
			api.GET('/enterprise-servers', { params: { query: { ...page, ...filter } }, signal }),
		site ? 'name' : 'organization'
	);
	const lines = useGet(
		() => ['enterprise-servers', 'sites', filter],
		(signal) => api.GET('/enterprise-servers/sites', { params: { query: filter }, signal }),
		() => site
	);
	let order = $state('name');
	/** The groups that somebody opened or closed. It holds for this filter: what another one finds is never in a closed group. */
	const turned = new SvelteMap<string, boolean>();
	const mark = $derived((id: string) => JSON.stringify([filter, id]));

	/** One order for all groups. The API sorted a list that is not all here. */
	const rows = $derived.by(() => {
		const list = distinct<Row>(all.data?.items ?? [], (s) => String(s.id));
		const sort = cols.find((c) => c.id === order.replace(/^-/, ''))?.sort;
		return sort && !all.data?.more ? sorted(list, sort, order.startsWith('-')) : list;
	});
	const far = $derived(site && all.data?.more === true);
	const sizes = $derived(new Map(lines.data?.items.map((l) => [l.site.id, l])));
	const groups = $derived(
		far
			? (lines.data?.items ?? []).map((l) =>
					headOf(l.site.id, l.site.id === '0' ? undefined : l.site)
				)
			: site
				? bySite(rows)
				: byOrganization(rows)
	);
	const isOpen = $derived((id: string) => turned.get(mark(id)) ?? !far);
	/** The heads of the columns stand above the first open group. The others have them for a screen reader. */
	const first = $derived(groups.find((g) => isOpen(g.id))?.id);
	const plain = $derived(cols.map((c) => ({ ...c, sort: undefined })));
	const places = $derived(groups.filter((g) => g.id !== '0').length);
	const note = $derived(
		all.data &&
			(site && places > 0
				? `${count(all.data.total)} at ${plural(places, 'site')}`
				: count(all.data.total))
	);
</script>

<Panel title="Servers" ask={all} {note}>
	{#snippet children(list)}
		{#if list.total === 0}<Said {nothing} height={160} />
		{:else if far && lines.error}
			<Said trouble={troubleOf(lines.error)} height={160} again={() => void lines.refetch()} />
		{/if}
		<div class={['groups', { far }]}>
			{#each groups as g (g.id)}
				{const line = $derived(sizes.get(g.id))}
				<Head
					name={g.name}
					detail={g.detail}
					size={!site && list.more
						? ''
						: sizeOf(line?.servers ?? g.rows.length, line ? line.bytes_day : undefined, why)}
					open={isOpen(g.id)}
					onturn={() => turned.set(mark(g.id), !isOpen(g.id))}
				>
					<div class={{ headless: !far && g.id !== first }}>
						{#if far}<SiteRows group={g} {filter} {cols} />
						{:else}<DataTable
								caption="Servers: {g.name}"
								cols={list.more || g.id !== first ? plain : cols}
								rows={g.rows}
								key={(r) => String(r.id)}
								bind:order
							/>{/if}
					</div>
				</Head>
			{/each}
		</div>
		{#if !site}<More ask={all} shown={rows.length} />{/if}
	{/snippet}
</Panel>

<style>
	/* Each group is a table of its own, and their columns stand below each other. */
	@media (min-width: 1200px) {
		.groups :global(table) {
			table-layout: fixed;
		}
		.groups :global(:is(th, td):nth-child(1)) {
			width: 15%;
		}
		.groups :global(:is(th, td):nth-child(2)) {
			width: 19%;
		}
		.groups :global(:is(th, td):nth-child(3)) {
			width: 17%;
		}
		.groups :global(:is(th, td):nth-child(4)) {
			width: 11%;
		}
		.groups :global(:is(th, td):nth-child(5)) {
			width: 9%;
		}
		.groups :global(:is(th, td):nth-child(6)) {
			width: 12%;
		}
	}
	.headless :global(th) {
		padding-block: 0;
		border: 0;
		font-size: 0;
		line-height: 0;
	}
</style>
