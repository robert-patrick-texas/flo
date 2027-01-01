<script lang="ts">
	/**
	 * VPNs, zero trust services and partners: the encrypted traffic outside the firewall beside what comes out of it inside. A click on one shows
	 * its tunnels over time, and what it is used for. Admins add, change and delete here.
	 */
	import { api } from '#lib/api/client.ts';
	import type { Connection } from '#lib/admin/connections.ts';
	import ConnectionForm from '#lib/admin/ConnectionForm.svelte';
	import Remove from '#lib/admin/Remove.svelte';
	import { useGet } from '#lib/ask/ask.ts';
	import { plural } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import Partial from '#lib/frame/Partial.svelte';
	import { rooted } from '#lib/root.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Detail from './Detail.svelte';
	import Table from './Table.svelte';
	import { headline, numbersOf, rowsOf } from './tunnels.ts';

	const body = $derived({ time: focus.time });
	const compared = useGet(
		() => ['connections', 'compare', body],
		(signal) => api.POST('/connections/compare', { body, signal })
	);
	const typed = useGet(
		() => ['connections', 'list'],
		(signal) => api.GET('/connections', { params: { query: { limit: 1000 } }, signal })
	);
	const admin = $derived(session.may('admin'));
	const rows = $derived(compared.data ? rowsOf(compared.data, typed.data?.items ?? []) : []);
	const chosen = $derived(rows.find((r) => String(r.id) === focus.option('connection')));
	let editing = $state.raw<Connection | 'new' | null>(null);
	let removing = $state.raw<Connection | null>(null);
	/** A click on the chosen one takes the choice back. */
	function choose(id: number): void {
		clicked = chosen?.id !== id;
		focus.setOption('connection', clicked ? String(id) : null);
	}

	let grid = $state<HTMLElement>();
	/** The panel with its tunnels opens below the list, and that can be below the window. A page that opens with one stays at its headline. */
	let clicked = false;
	$effect(() => {
		if (chosen && clicked) grid?.children[1]?.scrollIntoView({ block: 'nearest' });
		clicked = false;
	});
</script>

<svelte:head><title>VPN and partners · flo</title></svelte:head>
<main>
	<div class="hero">
		<div class={{ old: compared.isPlaceholderData }}>
			<h1>
				{#if compared.error}No answer{:else if compared.data}{headline(compared.data)}{/if}
			</h1>
			<p class="lead">
				Outside is the encrypted traffic. Inside is what comes out of it. Never add the two.
			</p>
		</div>
		{#if admin}<div class="acts">
				<a class="quiet" href={rooted('/admin/imports?kind=connections')}>Import a file</a>
				<button class="control" onclick={() => (editing = 'new')}>Add a connection</button>
			</div>{/if}
	</div>
	{#if compared.data?.counting}<p class="banner" role="status">
			flo is counting the stored days by tunnel. Until that is done, the outside is not known.
		</p>{/if}
	{#if !focus.empty}<p class="banner">
			This page is about whole connections. Only the period of the selection counts here.
		</p>{/if}
	<Partial info={rows.length > 0 ? compared.data?.info : undefined} />
	<div class="grid" bind:this={grid}>
		<Panel
			title="VPN and partners"
			note={compared.data ? plural(compared.data.total, 'connection') : undefined}
			ask={compared}
			height={320}
			{...rows.length > 0 ? { table: () => numbersOf(rows) } : {}}
		>
			{#snippet children(a)}
				<Table
					{rows}
					info={a.info}
					{chosen}
					onchoose={choose}
					onchange={admin ? (c) => (editing = c) : undefined}
					ondelete={admin ? (c) => (removing = c) : undefined}
				/>
			{/snippet}
		</Panel>
		{#if chosen}<Detail row={chosen} />{/if}
	</div>
</main>
{#if editing}<ConnectionForm
		connection={editing === 'new' ? undefined : editing}
		onclose={() => (editing = null)}
	/>{/if}
{#if removing}
	{const c = $derived(removing)}
	<Remove
		name={c.name}
		onclose={() => (removing = null)}
		send={() =>
			api.DELETE('/connections/{id}', {
				params: { path: { id: c.id }, query: { revision: c.revision } }
			})}
	>
		<p>You cannot undo this. What flo counted for its tunnels goes too. No total changes.</p>
	</Remove>
{/if}

<style>
	.hero {
		display: flex;
		flex-wrap: wrap;
		align-items: start;
		justify-content: space-between;
		gap: 8px 24px;
		margin-bottom: 20px;
	}
	h1 {
		min-height: 1.2em;
	}
	.acts {
		display: flex;
		align-items: center;
		gap: 12px;
	}
	.old {
		opacity: 0.55;
	}
	.banner {
		margin: 0 0 16px;
	}
	p {
		margin: 0;
	}
</style>
