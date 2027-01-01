<script lang="ts">
	/** One host: what it is, who it talks to, what it serves, and what is new. The address comes from the selection. */
	import { api } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import Networks from '#lib/entity/Networks.svelte';
	import { hostIn } from '#lib/entity/thing.ts';
	import Thing from '#lib/entity/Thing.svelte';
	import Uses from '#lib/entity/Uses.svelte';
	import AddressCard from '#lib/explore/AddressCard.svelte';
	import AddressWays from '#lib/explore/AddressWays.svelte';
	import { explore } from '#lib/explore/choices.ts';
	import ConversationsPanel from '#lib/explore/ConversationsPanel.svelte';
	import Hero from '#lib/explore/Hero.svelte';
	import OtherEndPanel from '#lib/explore/OtherEndPanel.svelte';
	import RankPanel from '#lib/explore/RankPanel.svelte';
	import { scopeOf } from '#lib/explore/subject.ts';
	import TrafficPanel from '#lib/explore/TrafficPanel.svelte';
	import { plural } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import Partial from '#lib/frame/Partial.svelte';
	import Said from '#lib/frame/Said.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';

	const address = $derived(hostIn(focus.terms));
	const body = $derived(focus.ask());
	const host = useGet(
		() => ['host-page', address, body],
		(signal) =>
			api.POST('/hosts/{address}', {
				params: { path: { address: address ?? '' } },
				body,
				signal
			}),
		() => address !== null
	);
	const h = $derived(host.data);
	const known = $derived(h && h.info.coverage.status !== 'none');
</script>

<svelte:head><title>{address ? scopeOf(focus.terms) : 'Host'} · flo</title></svelte:head>
<main>
	{#if address === null}
		<h1>One host</h1>
		<Said
			height={320}
			nothing="Type an address in the search box, such as 192.0.2.77, or click a host on any page."
		/>
	{:else}
		<Thing
			kind="Host"
			facts={[
				{ text: h?.about.name ?? '' },
				{ text: known && h && h.hosts !== null ? `talks to ${plural(h.hosts, 'host')}` : '' },
				{ text: known && h?.serves.length ? 'serves others' : '' }
			]}
			links={[
				{ text: 'Open as a server', href: focus.href('/servers') },
				{ text: 'Open in Explore', href: explore('/address') }
			]}
		/>
		<Hero />
		<Partial info={h?.info} />
		<div class="grid">
			<AddressWays {address} />
			<TrafficPanel span={8} full={explore('/time')} />
			<div class="stack">
				<AddressCard {address} />
				<OtherEndPanel />
			</div>
			<Panel
				title="What it serves"
				note="Conversations that others began"
				span={7}
				height={220}
				ask={host}
			>
				{#snippet children(a)}
					<Uses rows={a.serves} more={a.more_serves} unstarted={a.unstarted} />
				{/snippet}
			</Panel>
			<Panel title="Networks it contacts for the first time" span={5} height={220} ask={host}>
				{#snippet children(a)}<Networks
						list={a.new}
						since={a.new_since}
						note={a.new_note}
					/>{/snippet}
			</Panel>
			<RankPanel
				title="Who it talks to"
				field="far.host"
				name="Host"
				span={6}
				start={12}
				height={360}
			/>
			<RankPanel
				title="By service"
				note="Protocol, and port of the side that answered"
				field="service"
				name="Service"
				span={6}
				start={12}
				height={360}
			/>
			<ConversationsPanel height={480} />
		</div>
	{/if}
</main>
