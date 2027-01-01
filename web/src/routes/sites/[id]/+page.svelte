<script lang="ts">
	/** One site: who and what uses its capacity, what it depends on elsewhere, and its routers. */
	import { page } from '$app/state';
	import { api, type Schema } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import CircuitPanel from '#lib/dashboards/CircuitPanel.svelte';
	import Needs from '#lib/entity/Needs.svelte';
	import { pageOf } from '#lib/entity/open.ts';
	import Routers from '#lib/entity/Routers.svelte';
	import Thing from '#lib/entity/Thing.svelte';
	import ThingPage from '#lib/entity/ThingPage.svelte';
	import ChangePanel from '#lib/explore/ChangePanel.svelte';
	import { explore } from '#lib/explore/choices.ts';
	import ConversationsPanel from '#lib/explore/ConversationsPanel.svelte';
	import Hero from '#lib/explore/Hero.svelte';
	import ToolLinks from '#lib/help/ToolLinks.svelte';
	import OtherEndPanel from '#lib/explore/OtherEndPanel.svelte';
	import RankPanel from '#lib/explore/RankPanel.svelte';
	import { scopeOf } from '#lib/explore/subject.ts';
	import TrafficPanel from '#lib/explore/TrafficPanel.svelte';
	import Panel from '#lib/frame/Panel.svelte';
	import Partial from '#lib/frame/Partial.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';

	const id = $derived(Number(page.params['id']));
	const body = $derived(focus.ask());
	const site = useGet(
		() => ['site-page', id, body],
		(signal) => api.POST('/sites/{id}/page', { params: { path: { id } }, body, signal })
	);
	const routers = useGet(
		() => ['routers', 'of-site', id],
		(signal) => api.GET('/routers', { params: { query: { site: id, limit: 1000 } }, signal })
	);
	const KINDS: Record<Schema['Site']['kind'], string> = {
		field: 'Field site',
		'data-center': 'Data center',
		gateway: 'Gateway'
	};
	const s = $derived(site.data?.site);
	const circuits: Schema['Panel'] = {
		id: 'circuits',
		title: 'Its circuits against their rate',
		visual: 'bars',
		source: 'listCircuitUse',
		width: 12,
		height: 5
	};
</script>

<svelte:head><title>{scopeOf(focus.terms)} · flo</title></svelte:head>
<ThingPage error={site.error}>
	<Thing
		kind={s ? KINDS[s.kind] : 'Site'}
		facts={[
			{ text: s?.region?.name ?? '' },
			...(s?.behind ?? []).map((g) => ({
				text: `DMZ or VPN at the firewall of ${g.name}`,
				href: pageOf(g)
			})),
			...(site.data?.facts ?? []).map((text) => ({ text }))
		]}
		links={[
			{ text: 'On the map', href: explore('/map') },
			{ text: 'Open in Explore', href: explore() }
		]}
	/>
	{#if s}<ToolLinks of={{ kind: 'site', name: s.name, code: s.code }} />{/if}
	<Hero />
	<Partial info={site.data?.info} />
	<div class="grid">
		<TrafficPanel height={450} full={explore('/time')} />
		<ChangePanel />
		<CircuitPanel panel={circuits} height={360} />
		<Panel
			title="Servers at other sites that it uses most"
			note="Conversations that began here"
			height={300}
			ask={site}
		>
			{#snippet children(a)}
				<Needs
					caption="Servers at other sites"
					rows={a.depends_on}
					clients
					nothing="Nobody here was seen to use a server at another site."
				/>
			{/snippet}
		</Panel>
		<RankPanel
			title="Sites it talks to"
			field="far.site"
			name="Site"
			height={300}
			full={explore('/rankings', { by: 'far.site' })}
		/>
		<RankPanel
			title="Busiest hosts here"
			field="near.host"
			name="Host"
			height={300}
			full={explore('/rankings', { by: 'near.host' })}
		/>
		<OtherEndPanel />
		<Panel title="Its routers" height={120} ask={routers}>
			{#snippet children(a)}<Routers
					rows={a.items}
					gateway={s?.behind?.length
						? {
								name: s.behind.map((g) => g.name).join(' or '),
								counted_by: site.data?.counted_by ?? []
							}
						: undefined}
				/>{/snippet}
		</Panel>
		<ConversationsPanel height={480} />
	</div>
</ThingPage>
