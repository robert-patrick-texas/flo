<script lang="ts">
	/** One address as a server. A server with several addresses has a page for all of them, and this one names it. */
	import { api } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import { pageOf } from '#lib/entity/open.ts';
	import ServerView from '#lib/entity/ServerView.svelte';
	import { hostIn } from '#lib/entity/thing.ts';
	import Thing from '#lib/entity/Thing.svelte';
	import AddressCard from '#lib/explore/AddressCard.svelte';
	import { explore } from '#lib/explore/choices.ts';
	import Said from '#lib/frame/Said.svelte';
	import { rooted } from '#lib/root.ts';
	import { focus } from '#lib/state/focus.svelte.ts';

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
	const about = $derived(server.data?.about);
	const name = $derived(about?.name.split('.')[0] || address || '');
</script>

<svelte:head><title>{address ? `Server ${name}` : 'Server'} · flo</title></svelte:head>
<main>
	{#if address === null}
		<h1>One server</h1>
		<Said
			height={320}
			nothing="Type an address in the search box, such as 192.0.2.77, or click a server on any page."
		>
			<p>
				Your servers are under <a href={rooted('/enterprise-servers')}>Definitions, Servers</a>.
			</p>
		</Said>
	{:else}
		<Thing
			kind="Server"
			facts={[
				{ text: name === address ? '' : address },
				{
					text: about?.server ? `One address of ${about.server.name}` : '',
					href: pageOf(about?.server)
				},
				{ text: about?.site.name ?? '', href: pageOf(about?.site) },
				{ text: about?.organization?.name ?? '' }
			]}
			links={[
				{ text: 'Open as a host', href: focus.href('/hosts') },
				{ text: 'Open in Explore', href: explore('/address') }
			]}
		/>
		<ServerView {name} ask={server}>
			{#snippet card()}<AddressCard {address} />{/snippet}
		</ServerView>
	{/if}
</main>

<style>
	p {
		margin: 0;
		color: var(--ink-secondary);
	}
</style>
