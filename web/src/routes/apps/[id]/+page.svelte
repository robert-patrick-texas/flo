<script lang="ts">
	/** One application: who depends on it, from where, and which servers answer. */
	import { page } from '$app/state';
	import { api, type Schema } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import EndCell from '#lib/explore/EndCell.svelte';
	import Thing from '#lib/entity/Thing.svelte';
	import ThingPage from '#lib/entity/ThingPage.svelte';
	import { explore } from '#lib/explore/choices.ts';
	import ConversationsPanel from '#lib/explore/ConversationsPanel.svelte';
	import { some } from '#lib/explore/fields.ts';
	import Hero from '#lib/explore/Hero.svelte';
	import MapPanel from '#lib/explore/MapPanel.svelte';
	import OtherEndPanel from '#lib/explore/OtherEndPanel.svelte';
	import RankPanel from '#lib/explore/RankPanel.svelte';
	import TrafficPanel from '#lib/explore/TrafficPanel.svelte';
	import { count, plural, words } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import Partial from '#lib/frame/Partial.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { nameOf } from '#lib/state/names.svelte.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';

	const id = $derived(Number(page.params['id']));
	const body = $derived(focus.ask());
	const app = useGet(
		() => ['app-page', id, body],
		(signal) => api.POST('/categories/{id}/page', { params: { path: { id } }, body, signal })
	);
	const a = $derived(app.data);
	const [bySite] = some('near.site');
	type Use = Schema['ServerUse'];
	const cols: Col<Use>[] = [
		{ id: 'server', name: 'Server', cell: server, sort: (r) => r.server.name || r.server.address },
		{
			id: 'clients',
			name: 'Clients',
			text: (r) => count(r.clients),
			sort: (r) => r.clients,
			right: true
		},
		{
			id: 'sites',
			name: 'Sites',
			text: (r) => count(r.sites),
			sort: (r) => r.sites,
			right: true,
			minor: true
		},
		{
			id: 'bytes',
			name: 'Traffic',
			text: (r) => words(r.bytes, 'bytes'),
			sort: (r) => r.bytes,
			right: true
		}
	];
	const known = (n: number | null | undefined, one: string, before = ''): string =>
		n == null ? '' : before + plural(n, one);
</script>

{#snippet server(r: Use)}<EndCell end={r.server} page="/servers" />{/snippet}

<svelte:head><title>{nameOf('app', String(id))} · flo</title></svelte:head>
<ThingPage error={app.error}>
	<Thing
		kind="Application"
		facts={[
			{ text: known(a?.hosts, 'host', 'used by ') },
			{ text: known(a?.sites, 'site', 'from ') },
			{ text: a?.outside ? `and ${plural(a.outside, 'host')} outside` : '' }
		]}
		links={[
			{ text: 'What belongs to it', href: focus.href('/applications') },
			{ text: 'Open in Explore', href: explore() }
		]}
	/>
	<Hero />
	<Partial info={a?.info} />
	<div class="grid">
		<TrafficPanel by={bySite} span={8} full={explore('/time', { by: 'near.site' })} />
		<div class="stack">
			<OtherEndPanel />
			<RankPanel title="By service" field="service" name="Service" />
		</div>
		<Panel title="Its servers" note="Who answers" span={6} height={380} ask={app}>
			{#snippet children(x)}
				<DataTable
					caption="Servers of this application"
					{cols}
					rows={x.servers}
					key={(r) => r.server.address}
					height={420}
					nothing="No server of it was seen in this period."
				/>
				{#if x.more_servers}
					<p>These are the {x.servers.length} with the most traffic. There are more.</p>
				{/if}
			{/snippet}
		</Panel>
		<RankPanel
			title="Sites that use it most"
			field="near.site"
			name="Site"
			span={6}
			steps={[5, 10, 14, 30, 50]}
			start={14}
			height={380}
			trend
			full={explore('/rankings', { by: 'near.site' })}
		/>
		<MapPanel full={explore('/map')} />
		<RankPanel
			title="Hosts that use it most"
			field="near.host"
			name="Host"
			span={5}
			steps={[5, 10, 14, 30, 50]}
			start={14}
			height={380}
			full={explore('/rankings', { by: 'near.host' })}
		/>
		<ConversationsPanel height={480} />
	</div>
</ThingPage>

<style>
	p {
		margin: 8px 0 0;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
</style>
