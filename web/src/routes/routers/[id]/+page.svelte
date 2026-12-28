<script lang="ts">
	/** One router: how it does, what it sends, what passes through it, and what happened to it. */
	import { page } from '$app/state';
	import RouterReport from '#lib/admin/RouterReport.svelte';
	import Tiles from '#lib/admin/Tiles.svelte';
	import { numbered } from '#lib/admin/lists.ts';
	import { api } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import Lines from '#lib/entity/Lines.svelte';
	import { pageOf } from '#lib/entity/open.ts';
	import { eventCols, tilesOf } from '#lib/entity/router.ts';
	import Thing from '#lib/entity/Thing.svelte';
	import ThingPage from '#lib/entity/ThingPage.svelte';
	import { explore } from '#lib/explore/choices.ts';
	import ConversationsPanel from '#lib/explore/ConversationsPanel.svelte';
	import Hero from '#lib/explore/Hero.svelte';
	import { atSite } from '#lib/explore/line.ts';
	import LineHosts from '#lib/explore/LineHosts.svelte';
	import { scopeOf } from '#lib/explore/subject.ts';
	import TrafficPanel from '#lib/explore/TrafficPanel.svelte';
	import ToolLinks from '#lib/help/ToolLinks.svelte';
	import Panel from '#lib/frame/Panel.svelte';
	import Partial from '#lib/frame/Partial.svelte';
	import { rooted } from '#lib/root.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import DataTable from '#lib/table/DataTable.svelte';

	const id = $derived(Number(page.params['id']));
	const body = $derived(focus.ask());
	const router = useGet(
		() => ['router-page', id, body],
		(signal) => api.POST('/routers/{id}/page', { params: { path: { id } }, body, signal })
	);
	const r = $derived(router.data?.router);
</script>

<svelte:head><title>{scopeOf(focus.terms)} · flo</title></svelte:head>
<ThingPage error={router.error}>
	<Thing
		kind="Router"
		facts={[
			{ text: r?.site.name ? `at ${r.site.name}` : '', href: r && pageOf(r.site) },
			{ text: r?.address ?? '' }
		]}
		links={[
			...(session.may('admin') ? [{ text: 'Change', href: rooted(`/admin/routers/${id}`) }] : []),
			{ text: 'Open in Explore', href: explore() }
		]}
	/>
	{#if r}<ToolLinks of={{ kind: 'router', name: r.name }} />{/if}
	<Hero />
	<Partial info={router.data?.info} />
	{#if r}<div class="tiles"><Tiles tiles={tilesOf(r.health)} /></div>{/if}
	<div class="grid">
		<TrafficPanel span={12} height={320} full={explore('/time')} />
		<Panel title="Its interfaces" height={120} ask={router}>
			{#snippet children(a)}<Lines rows={a.interfaces} />
				{#if a.more_interfaces}<p>
						These are {a.interfaces.length} of them. It has more.
					</p>{/if}{/snippet}
		</Panel>
		<Panel title="What it sends to flo" span={4} height={280} ask={router}>
			{#snippet children(a)}<RouterReport report={a.report} />{/snippet}
		</Panel>
		{#if r}<LineHosts site={r.site} height={300} />{/if}
		<Panel title="What happened to it" note="In this period" height={120} ask={router}>
			{#snippet children(a)}
				<DataTable
					caption="Events of this router"
					cols={eventCols}
					rows={numbered(a.events)}
					key={(e) => String(e.n)}
					height={320}
					nothing="Nothing that flo noticed."
				/>
				{#if a.more_events}<p>
						These are the newest {a.events.length}. An earlier period shows the older ones.
					</p>{/if}
			{/snippet}
		</Panel>
		{#if r}<ConversationsPanel height={480} {...atSite(r.site)} />{/if}
	</div>
</ThingPage>

<style>
	.tiles {
		margin-bottom: 16px;
	}
	p {
		margin: 8px 0 0;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
</style>
