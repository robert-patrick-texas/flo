<script lang="ts">
	/** How flo asks routers for their interfaces and counters. No secret is ever shown. */
	import { api, type Schema } from '#lib/api/client.ts';
	import Acts from '#lib/admin/Acts.svelte';
	import Badge from '#lib/admin/Badge.svelte';
	import Listing from '#lib/admin/Listing.svelte';
	import { type OrderOf, usePages } from '#lib/admin/lists.ts';
	import Remove from '#lib/admin/Remove.svelte';
	import SnmpForm from '#lib/admin/SnmpForm.svelte';
	import Title from '#lib/admin/Title.svelte';
	import { count } from '#lib/format.ts';
	import type { Col } from '#lib/table/DataTable.svelte';
	import { at } from '#lib/time.ts';

	type Row = Schema['SnmpCredential'];
	type Order = OrderOf<'/snmp-credentials'>;
	let editing = $state.raw<Row | 'new' | null>(null);
	let removing = $state.raw<Row | null>(null);
	const credentials = usePages<Row, Order>(
		() => ['snmp-credentials'],
		(page, signal) =>
			api.GET('/snmp-credentials', { params: { query: { ...page, state: 'all' } }, signal }),
		'name'
	);
	const LEVEL = {
		authPriv: 'signed and encrypted',
		authNoPriv: 'signed',
		noAuthNoPriv: 'no protection'
	};
	const how = (r: Row): string =>
		r.version === 'v2c'
			? 'v2c, community as plain text'
			: `v3, ${[r.user_name, r.level && LEVEL[r.level], r.auth_protocol, r.priv_protocol].filter(Boolean).join(', ')}`;
	const cols: Col<Row, Order>[] = [
		{ id: 'name', name: 'Credential', cell: name, sort: (r) => r.name },
		{ id: 'version', name: 'How', text: how, sort: (r) => r.version },
		{
			id: 'routers',
			name: 'Routers',
			text: (r) => count(r.routers),
			sort: (r) => r.routers,
			right: true
		},
		{
			id: 'updated_at',
			name: 'Changed',
			whole: true,
			text: (r) => at(r.updated_at),
			sort: (r) => r.updated_at,
			minor: true
		},
		{ id: 'do', name: 'Do', cell: act }
	];
</script>

{#snippet name(r: Row)}
	{r.name}
	{#if r.default}<Badge tone="good" text="Default" />{/if}
	{#if !r.enabled}<Badge tone="neutral" text="Disabled" />{/if}
{/snippet}
{#snippet act(r: Row)}<Acts
		name={r.name}
		onchange={() => (editing = r)}
		ondelete={() => (removing = r)}
	/>{/snippet}

<Title
	title="SNMP credentials"
	lead="flo asks a router for its interfaces once a day. It asks nothing until a credential is here. The secrets are stored encrypted, and no page shows them."
>
	<button class="control" onclick={() => (editing = 'new')}>Add a credential</button>
</Title>
<Listing
	title="Credentials"
	ask={credentials}
	{cols}
	key={(r) => String(r.id)}
	nothing="No credential yet. flo asks no router over SNMP until you add one."
/>
{#if editing}<SnmpForm
		credential={editing === 'new' ? undefined : editing}
		onclose={() => (editing = null)}
	/>{/if}
{#if removing}
	{const r = $derived(removing)}
	<Remove
		name={r.name}
		onclose={() => (removing = null)}
		send={() =>
			api.DELETE('/snmp-credentials/{id}', {
				params: { path: { id: r.id }, query: { revision: r.revision } }
			})}
	/>
{/if}
