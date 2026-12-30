<script lang="ts">
	/** Servers behind the firewall that the Internet reaches by a public address. */
	import { api, type Schema } from '#lib/api/client.ts';
	import Acts from '#lib/admin/Acts.svelte';
	import Find from '#lib/admin/Find.svelte';
	import Listing from '#lib/admin/Listing.svelte';
	import { addressOrder, usePages, type OrderOf } from '#lib/admin/lists.ts';
	import Remove from '#lib/admin/Remove.svelte';
	import ServerForm from '#lib/admin/ServerForm.svelte';
	import { hasPorts, protocolName } from '#lib/admin/words.ts';
	import Head from '#lib/define/Head.svelte';
	import Show from '#lib/define/Show.svelte';
	import { toHost } from '#lib/entity/open.ts';
	import { phone } from '#lib/explore/screen.ts';
	import { rooted } from '#lib/root.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import type { Term } from '#lib/state/terms.ts';
	import type { Col } from '#lib/table/DataTable.svelte';
	import { at } from '#lib/time.ts';

	type Row = Schema['PublishedServer'];
	type By = OrderOf<'/published-servers'>;
	let find = $state('');
	let editing = $state.raw<Row | 'new' | null>(null);
	let removing = $state.raw<Row | null>(null);
	const servers = usePages<Row, By>(
		() => ['published-servers', find],
		(page, signal) =>
			api.GET('/published-servers', { params: { query: { ...page, find } }, signal }),
		'name'
	);
	const next = $derived(
		session.may('admin')
			? ' Add one, or import a file.'
			: session.may('operator')
				? ' Add one.'
				: ''
	);
	const end = (r: Row, address: string, port: number): string =>
		!hasPorts(r.protocol)
			? address
			: `${address.includes(':') ? `[${address}]` : address} ${port === 0 ? 'all ports' : port}`;
	/** What reached the server at its port and what it sent from there, beside its address. */
	const service = (r: Row): Term[] => [
		{ field: 'protocol', op: 'is', values: [String(r.protocol)] },
		...(r.server_port > 0
			? [{ field: 'near.port', op: 'is' as const, values: [String(r.server_port)] }]
			: [])
	];
	const cols: Col<Row, By>[] = [
		{ id: 'name', name: 'Application', cell: named, sort: (r) => r.name },
		{
			id: 'public_address',
			name: 'Public',
			cell: outside,
			sort: (r) => addressOrder(r.public_address)
		},
		{
			id: 'server_address',
			name: 'Server',
			cell: inside,
			sort: (r) => addressOrder(r.server_address),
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
			id: 'from',
			name: 'Since',
			whole: true,
			text: (r) => at(r.from, 'Always'),
			sort: (r) => r.from,
			minor: true
		},
		{ id: 'source', name: 'From', text: (r) => r.source, sort: (r) => r.source, minor: true },
		{ id: 'do', name: session.may('operator') ? 'Do' : '', cell: act }
	];
</script>

{#snippet named(r: Row)}{r.name}{#if r.to}<small class="until">
			Until {at(r.to)}
		</small>{/if}{/snippet}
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
		{...session.may('operator') ? { onchange: () => (editing = r) } : {}}
		{...session.may('admin') ? { ondelete: () => (removing = r) } : {}}
	>
		<Show
			field="near.host"
			id={r.server_address}
			name={r.name}
			text={phone.current ? 'Traffic' : 'Show traffic'}
			also={service(r)}
		/>
	</Acts>{/snippet}

<svelte:head><title>Published servers · flo</title></svelte:head>
<main>
	<Head
		title="Published servers"
		lead="With this list flo joins the traffic outside the firewall to the server inside that answered it."
	>
		{#if session.may('operator')}<button class="control" onclick={() => (editing = 'new')}>
				Add a server
			</button>{/if}
	</Head>
	<Listing
		title="Published servers"
		ask={servers}
		{cols}
		key={(r) => String(r.id)}
		nothing={find ? `No server has "${find}" in it.` : `No published server yet.${next}`}
	>
		{#snippet filters()}
			<Find label="Find a server" bind:value={find} />
			{#if session.may('admin')}<a
					class="quiet"
					href={rooted('/admin/imports?kind=published-servers')}
				>
					Import a file
				</a>{/if}
		{/snippet}
	</Listing>
</main>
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
	>
		<p>This cannot be undone. To keep it for older flows, change it and give it an end instead.</p>
	</Remove>
{/if}

<style>
	p {
		margin: 0;
	}
	small {
		color: var(--ink-muted);
	}
	.until {
		display: block;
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
