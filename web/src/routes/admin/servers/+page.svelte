<script lang="ts">
	/** Servers behind the firewall that the Internet reaches by a public address. */
	import { api, type Schema } from '#lib/api/client.ts';
	import Acts from '#lib/admin/Acts.svelte';
	import Find from '#lib/admin/Find.svelte';
	import Listing from '#lib/admin/Listing.svelte';
	import { usePages } from '#lib/admin/lists.ts';
	import Remove from '#lib/admin/Remove.svelte';
	import ServerForm from '#lib/admin/ServerForm.svelte';
	import Title from '#lib/admin/Title.svelte';
	import { hasPorts, protocolName } from '#lib/admin/words.ts';
	import { toHost } from '#lib/entity/open.ts';
	import { phone } from '#lib/explore/screen.ts';
	import { rooted } from '#lib/root.ts';
	import type { Col } from '#lib/table/DataTable.svelte';
	import { at } from '#lib/time.ts';

	type Row = Schema['PublishedServer'];
	let find = $state('');
	let editing = $state.raw<Row | 'new' | null>(null);
	let removing = $state.raw<Row | null>(null);
	const servers = usePages(
		() => ['published-servers', find],
		(page, signal) =>
			api.GET('/published-servers', { params: { query: { ...page, find } }, signal })
	);
	const end = (r: Row, address: string, port: number): string =>
		!hasPorts(r.protocol)
			? address
			: `${address.includes(':') ? `[${address}]` : address} ${port === 0 ? 'all ports' : port}`;
	const cols: Col<Row>[] = [
		{ id: 'name', name: 'Application', text: (r) => r.name, sort: (r) => r.name },
		{ id: 'public', name: 'Public', cell: outside, sort: (r) => r.public_address },
		{
			id: 'inside',
			name: 'Server',
			cell: inside,
			sort: (r) => r.server_address,
			minor: true
		},
		{
			id: 'site',
			name: 'Site',
			text: (r) => r.site?.name ?? 'Not said',
			sort: (r) => r.site?.name,
			minor: true
		},
		{
			id: 'since',
			name: 'Since',
			whole: true,
			text: (r) => at(r.from, 'Always'),
			sort: (r) => r.from,
			minor: true
		},
		{ id: 'source', name: 'From', text: (r) => r.source, sort: (r) => r.source, minor: true },
		{ id: 'do', name: 'Do', cell: act }
	];
</script>

<!-- A phone has no room for the column of the server: there it stands below its public address. -->
{#snippet outside(r: Row)}<div class="ends">
		{end(r, r.public_address, r.public_port)}
		<small>{protocolName(r.protocol)}</small>
		{#if phone.current}<div class="to">
				<span aria-hidden="true">→</span><span class="sr-only">leads to</span>
				{@render inside(r)}
			</div>{/if}
	</div>{/snippet}
{#snippet inside(r: Row)}<button
		class="quiet inside"
		title="Open its page in Insight"
		onclick={() => toHost(r.server_address, '/servers')}
	>
		{end(r, r.server_address, r.server_port)}
	</button>{/snippet}
{#snippet act(r: Row)}<Acts
		name={r.name}
		onchange={() => (editing = r)}
		ondelete={() => (removing = r)}
	/>{/snippet}

<Title
	title="Published servers"
	lead="With this list flo joins the traffic outside the firewall to the server inside that answered it."
>
	<button class="control" onclick={() => (editing = 'new')}>Add a server</button>
</Title>
<Listing
	title="Published servers"
	ask={servers}
	{cols}
	key={(r) => String(r.id)}
	order="name"
	nothing={find
		? `No server has "${find}" in it.`
		: 'No published server yet. Add one, or import a file.'}
>
	{#snippet filters()}
		<Find label="Find a server" bind:value={find} />
		<a class="quiet" href={rooted('/admin/imports?kind=published-servers')}>Import a file</a>
	{/snippet}
</Listing>
{#if editing}<ServerForm
		server={editing === 'new' ? undefined : editing}
		onclose={() => (editing = null)}
	/>{/if}
{#if removing}
	{const r = $derived(removing)}
	<Remove
		name={r.name}
		onclose={() => (removing = null)}
		send={() =>
			api.DELETE('/published-servers/{id}', {
				params: { path: { id: r.id }, query: { revision: r.revision } }
			})}
	/>
{/if}

<style>
	small {
		color: var(--ink-muted);
	}
	.inside {
		min-height: max(20px, var(--touch));
		margin-left: -6px;
		white-space: normal;
		text-align: left;
	}
	/* A long IPv6 address breaks anywhere. The least width keeps each IPv4 address in one piece. */
	.ends {
		min-width: 106px;
		overflow-wrap: anywhere;
	}
	/* The same, and its padding. */
	.inside {
		min-width: 118px;
		overflow-wrap: anywhere;
	}
	.to {
		display: flex;
		gap: 4px;
	}
</style>
