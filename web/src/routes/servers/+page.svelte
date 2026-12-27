<script lang="ts">
	/** One server: who uses it, from which sites, what it needs to work, and what an outage would touch (R-21). */
	import { api, type Schema } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import RankBars from '#lib/charts/RankBars.svelte';
	import Needs from '#lib/entity/Needs.svelte';
	import { pageOf } from '#lib/entity/open.ts';
	import { hostIn } from '#lib/entity/thing.ts';
	import Thing from '#lib/entity/Thing.svelte';
	import Uses from '#lib/entity/Uses.svelte';
	import AddressCard from '#lib/explore/AddressCard.svelte';
	import { explore } from '#lib/explore/choices.ts';
	import ConversationsPanel from '#lib/explore/ConversationsPanel.svelte';
	import { pickOf } from '#lib/explore/pick.ts';
	import RankPanel from '#lib/explore/RankPanel.svelte';
	import TrafficPanel from '#lib/explore/TrafficPanel.svelte';
	import { percent, sum, words } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import Partial from '#lib/frame/Partial.svelte';
	import Said from '#lib/frame/Said.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import type { Numbers } from '#lib/table/numbers.ts';

	type Page = Schema['ServerPage'];
	const address = $derived(hostIn(focus.terms));
	const body = $derived(focus.ask());
	const server = useGet(
		() => ['server-page', address, body],
		(signal) =>
			api.POST('/servers/{address}', {
				params: { path: { address: address ?? '' } },
				body,
				signal
			}),
		() => address !== null
	);
	const s = $derived(server.data);
	/** What it did with the servers that it needs. The API gives the largest of these. */
	const own = $derived.by((): string => {
		const bytes = sum(s?.needs.map((n) => n.bytes) ?? []);
		return bytes ? `${s?.more_needs ? 'at least ' : ''}${words(bytes, 'bytes')}` : '';
	});
	const name = $derived(s?.about.name.split('.')[0] || address);
	const SHOWN = 14;
	const ofSites = (a: Page): Numbers => ({
		columns: [
			{ name: 'Site' },
			{ name: 'Hosts', measure: 'hosts' },
			{ name: 'Traffic', measure: 'bytes' },
			{ name: 'Last used', time: true }
		],
		rows: a.sites.map((x) => ({
			cells: [x.site.name, x.clients, x.bytes, Date.parse(x.last)],
			href: pageOf(x.site)
		}))
	});
	/** Most hosts first: they are who would call. */
	const bars = (a: Page) =>
		a.sites
			.toSorted((x, y) => y.clients - x.clients)
			.slice(0, SHOWN)
			.map((x) => ({ id: x.site.id, name: x.site.name, in: x.clients, out: undefined }));
</script>

<svelte:head><title>{address ? `Server ${name}` : 'Server'} · flo</title></svelte:head>
<main>
	{#if address === null}
		<h1>One server</h1>
		<Said
			height={320}
			nothing="Type an address in the search box, such as 192.0.2.77, or click a server on any page."
		/>
	{:else}
		<Thing
			kind="Server"
			facts={[
				{ text: name === address ? '' : address },
				{ text: s?.about.site.name ?? '', href: s && pageOf(s.about.site) },
				{ text: s?.about.organization?.name ?? '' }
			]}
			links={[
				{ text: 'Open as a host', href: focus.href('/hosts') },
				{ text: 'Open in Explore', href: explore('/address') }
			]}
		/>
		<div class="top">
			<h1>
				<span class="of">{name}:</span>
				{#if server.error}no answer{:else if s}{s.outage}{/if}
			</h1>
			<p class="lead">
				{#if s && !s.bytes && own}
					An outage would stop what it began itself: {own} in this period. The lists say with whom.
				{:else if s?.bytes}
					An outage would stop what they did with it: {words(s.bytes, 'bytes')} in this period{own
						? `, and what it began itself: ${own}`
						: ''}. The lists say who, from where, and for what.
				{:else}The lists say who uses it, from where, and for what.{/if}
			</p>
		</div>
		<Partial info={s?.info} />
		<div class="grid">
			<Panel
				title="Who uses it, by site"
				note="Different hosts"
				span={5}
				height={300}
				ask={server}
				table={ofSites}
			>
				{#snippet children(a)}
					{#if a.sites.length === 0}
						<Said nothing="Nobody was seen to use it." height={260} />
					{:else}
						<RankBars
							rows={bars(a)}
							measure="hosts"
							single
							picked={focus.picked('far.site')}
							onpick={pickOf('far.site')}
							href={(id) => pageOf(a.sites.find((x) => x.site.id === id)?.site)}
							rest={a.sites.length > SHOWN
								? `${a.sites.length - SHOWN} more sites. The table has them all`
								: undefined}
						/>
					{/if}
				{/snippet}
			</Panel>
			<Panel title="What it offers" span={7} height={300} ask={server}>
				{#snippet children(a)}
					<Uses rows={a.services} more={a.more_services} unstarted={null} />
				{/snippet}
			</Panel>
			<Panel
				title="What it needs to work"
				note="Conversations that it began itself"
				span={8}
				height={300}
				ask={server}
			>
				{#snippet children(a)}
					<Needs
						caption="Servers that it uses"
						rows={a.needs}
						nothing="It was not seen to use another server."
						height={560}
					/>
					{#if a.more_needs}<p>
							These are the {a.needs.length} with the most traffic. There are more.
						</p>{/if}
					{#if a.unstarted}
						<p>
							Nobody knows who started {percent(a.unstarted)} of its traffic. That is in no list here.
						</p>
					{/if}
				{/snippet}
			</Panel>
			<div class="stack">
				<AddressCard {address} />
				<RankPanel title="Busiest at the other end" field="far.host" name="Host" height={260} />
			</div>
			<TrafficPanel span={12} height={300} full={explore('/time')} />
			<ConversationsPanel height={480} />
		</div>
	{/if}
</main>

<style>
	.top {
		min-height: 88px;
		margin-bottom: 20px;
	}
	.top h1 {
		min-height: 44px;
	}
	p:not(.lead) {
		margin: 8px 0 0;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
</style>
