<script lang="ts">
	/** An enterprise server, with all of its addresses together. */
	import { page } from '$app/state';
	import { missing, type Server } from '#lib/admin/enterprise.ts';
	import { api, type Schema } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import { isPlace } from '#lib/charts/known.ts';
	import { pageOf } from '#lib/entity/open.ts';
	import ServerCard from '#lib/entity/ServerCard.svelte';
	import ServerView from '#lib/entity/ServerView.svelte';
	import Thing, { type Fact } from '#lib/entity/Thing.svelte';
	import ThingPage from '#lib/entity/ThingPage.svelte';
	import { explore } from '#lib/explore/choices.ts';
	import { plural } from '#lib/format.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { nameOf } from '#lib/state/names.svelte.ts';
	import { at, day } from '#lib/time.ts';

	const id = $derived(Number(page.params['id']));
	const body = $derived(focus.ask());
	const ask = useGet(
		() => ['enterprise-server-page', id, body],
		(signal) =>
			api.POST('/enterprise-servers/{id}/page', { params: { path: { id } }, body, signal })
	);
	const s = $derived(ask.data?.server.id === id ? ask.data.server : undefined);
	const name = $derived(s?.name ?? nameOf('server', String(id)));
	const MOST = 3;
	const sites = $derived.by((): Fact[] => {
		const all = new Map(
			(s?.entries ?? []).flatMap((e): [string, Schema['Ref']][] =>
				isPlace(e.site.id) ? [[e.site.id, e.site]] : []
			)
		);
		const some = [...all.values()].slice(0, MOST).map((x) => ({ text: x.name, href: pageOf(x) }));
		return [...some, { text: all.size > MOST ? plural(all.size - MOST, 'more site') : '' }];
	});
	const counted = (x: Server): string =>
		x.counted_since === null
			? missing(x)
			: `Counted since ${day(Date.parse(x.counted_since))}${x.counting ? '. Being counted again' : ''}`;
	const isPublic = $derived(s?.entries.some((e) => e.public !== 'no') ?? false);
</script>

<svelte:head><title>Server {name} · flo</title></svelte:head>
<ThingPage error={ask.error}>
	<Thing
		kind="Server"
		facts={s
			? [
					{ text: plural(s.entries.length, 'address', 'addresses') },
					...sites,
					{ text: counted(s) },
					{ text: s.to ? `${Date.parse(s.to) > Date.now() ? 'Ends' : 'Ended'} ${at(s.to)}` : '' }
				]
			: []}
		links={[{ text: 'Open in Explore', href: explore() }]}
	/>
	<ServerView {name} {ask}>
		{#snippet card()}<ServerCard {name} {ask} />{/snippet}
		{#snippet says()}
			{#if s?.reached}<p class="banner t-attention" role="status">
					<span aria-hidden="true">▲</span>
					{plural(s.reached, 'client')} on the Internet reached it in the past day, at an address that
					is not marked as public. Stop them at the firewall, or mark the address under Definitions, Servers.
				</p>
			{:else if isPublic && ask.data?.outside === 0}<p>
					It is public, and no client on the Internet was seen in this period.
				</p>{/if}
		{/snippet}
	</ServerView>
</ThingPage>

<style>
	p {
		margin: 8px 0 0;
		color: var(--ink-secondary);
		font-size: 13.5px;
	}
</style>
