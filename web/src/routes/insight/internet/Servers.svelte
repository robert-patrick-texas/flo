<script lang="ts">
	/** Published servers: what came to the public address, beside what reached the server. */
	import Badge from '#lib/admin/Badge.svelte';
	import type { Tone } from '#lib/admin/words.ts';
	import { api, type Schema } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import { count, words } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import { missing } from '#lib/frame/states.ts';
	import { pageOf } from '#lib/entity/open.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import { forServers, STATES } from './internet.ts';

	type Server = Schema['ServerJoined'];
	const chosen = $derived(forServers(focus.terms));
	const body = $derived({ time: focus.time, selection: chosen.terms });
	const servers = useGet(
		() => ['internet', 'servers', body],
		(signal) => api.POST('/internet/servers', { body, signal })
	);
	const TONE: Record<Server['state'], Tone> = {
		both: 'good',
		'outside-only': 'attention',
		'inside-only': 'attention',
		none: 'neutral',
		unknown: 'neutral'
	};
	const at = (address: string, port: number): string => (port ? `${address} : ${port}` : address);
	const cols: Col<Server>[] = [
		{ id: 'name', name: 'Server', cell: server, sort: (s) => s.server.name },
		{ id: 'where', name: 'Public address, and the server', cell: where, minor: true },
		{
			id: 'outside',
			name: 'Outside',
			text: (s) => words(s.outside_bytes, 'bytes'),
			sort: (s) => s.outside_bytes,
			right: true
		},
		{
			id: 'inside',
			name: 'Inside',
			text: (s) => words(s.inside_bytes, 'bytes'),
			sort: (s) => s.inside_bytes,
			right: true
		},
		{
			id: 'came',
			name: 'Clients outside',
			text: (s) => words(s.outside_clients, 'hosts'),
			sort: (s) => s.outside_clients,
			right: true,
			minor: true
		},
		{
			id: 'reached',
			name: 'Clients inside',
			text: (s) => words(s.inside_clients, 'hosts'),
			sort: (s) => s.inside_clients,
			right: true,
			minor: true
		},
		{ id: 'state', name: 'What happened', cell: state, sort: (s) => STATES[s.state] }
	];
</script>

{#snippet server(s: Server)}
	{s.server.name}
	{#if s.server.site}<small><a href={pageOf(s.server.site)}>{s.server.site.name}</a></small>{/if}
{/snippet}
{#snippet where(s: Server)}
	{at(s.server.public_address, s.server.public_port)}
	<small>
		<span aria-hidden="true">→</span><span class="sr-only">leads to</span>
		<a href={pageOf({ kind: 'server', id: s.server.server_address })}>
			{at(s.server.server_address, s.server.server_port)}
		</a>
	</small>
{/snippet}
{#snippet state(s: Server)}
	<Badge tone={TONE[s.state]} text={STATES[s.state]} />
	<small>{s.detail}</small>
{/snippet}

<Panel
	title="Published servers across the firewall"
	note={chosen.left
		? 'Only the site and the address of the selection count here'
		: 'Traffic with the Internet only'}
	span={8}
	ask={servers}
	height={260}
	table={(x) => ({
		columns: [
			{ name: 'Server' },
			{ name: 'Public address' },
			{ name: 'Server address' },
			{ name: 'Outside', measure: 'bytes' },
			{ name: 'Inside', measure: 'bytes' },
			{ name: 'Clients outside', measure: 'hosts' },
			{ name: 'Clients inside', measure: 'hosts' },
			{ name: 'What happened' }
		],
		rows: x.items.map((s) => ({
			cells: [
				s.server.name,
				at(s.server.public_address, s.server.public_port),
				at(s.server.server_address, s.server.server_port),
				s.outside_bytes,
				s.inside_bytes,
				s.outside_clients,
				s.inside_clients,
				s.detail
			]
		}))
	})}
>
	{#snippet children(x)}
		<DataTable
			caption="Each published server"
			{cols}
			rows={x.items}
			key={(s) => String(s.server.id)}
			height={440}
			nothing={chosen.terms.length > 0
				? 'No published server has this site or address.'
				: 'No server was published in this period. An admin adds them, or imports them from a file or the firewall.'}
		/>
		{#if x.total > x.items.length}<p>
				The {count(x.items.length)} busiest of {count(x.total)}.
			</p>{/if}
		{#each missing(x.info).slice(0, 3) as line, i (i)}<p>{line}</p>{/each}
	{/snippet}
</Panel>

<style>
	small {
		display: block;
		margin-top: 2px;
		color: var(--ink-muted);
	}
	p {
		margin: 10px 0 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
</style>
