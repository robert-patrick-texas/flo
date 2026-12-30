<script lang="ts">
	/** Who may sign in, and what each person may do. */
	import { api, type Schema } from '#lib/api/client.ts';
	import AccountForm from '#lib/admin/AccountForm.svelte';
	import { ROLE_NAME } from '#lib/admin/accounts.ts';
	import Acts from '#lib/admin/Acts.svelte';
	import Badge from '#lib/admin/Badge.svelte';
	import Filter from '#lib/admin/Filter.svelte';
	import Find from '#lib/admin/Find.svelte';
	import Listing from '#lib/admin/Listing.svelte';
	import { type OrderOf, usePages } from '#lib/admin/lists.ts';
	import PasswordForm from '#lib/admin/PasswordForm.svelte';
	import Remove from '#lib/admin/Remove.svelte';
	import Title from '#lib/admin/Title.svelte';
	import { count } from '#lib/format.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import type { Col } from '#lib/table/DataTable.svelte';
	import { at } from '#lib/time.ts';

	type Row = Schema['Account'];
	type Order = OrderOf<'/accounts'>;
	const STATES = [
		{ value: 'all', name: 'All' },
		{ value: 'on', name: 'Those who may sign in' },
		{ value: 'disabled', name: 'Disabled' }
	];
	let find = $state('');
	let editing = $state.raw<Row | 'new' | null>(null);
	let removing = $state.raw<Row | null>(null);
	let password = $state.raw<Row | null>(null);
	const accounts = usePages<Row, Order>(
		() => ['accounts', find, focus.option('state')],
		(page, signal) =>
			api.GET('/accounts', {
				params: {
					query: {
						...page,
						find,
						state: (focus.option('state') ?? 'all') as 'on' | 'disabled' | 'all'
					}
				},
				signal
			}),
		'name'
	);
	const cols: Col<Row, Order>[] = [
		{ id: 'name', name: 'Name', cell: name, sort: (r) => r.name },
		{ id: 'role', name: 'Role', text: (r) => ROLE_NAME[r.role], sort: (r) => r.role },
		{
			id: 'last_sign_in',
			name: 'Last sign-in',
			whole: true,
			text: (r) => at(r.last_sign_in),
			sort: (r) => r.last_sign_in,
			minor: true
		},
		{
			id: 'sessions',
			name: 'Open sessions',
			text: (r) => count(r.sessions),
			sort: (r) => r.sessions,
			right: true,
			minor: true
		},
		{ id: 'do', name: 'Do', cell: act }
	];
</script>

{#snippet name(r: Row)}
	{r.name}
	{#if !r.enabled}<Badge tone="neutral" text="Disabled" />{/if}
	<small class="second">{r.sign_in}{r.id === session.me?.id ? ', you' : ''}</small>
{/snippet}
{#snippet act(r: Row)}
	<Acts
		name={r.name}
		onchange={() => (editing = r)}
		{...r.id === session.me?.id ? {} : { ondelete: () => (removing = r) }}
	>
		<button class="quiet" onclick={() => (password = r)}>
			Password<span class="sr-only"> of {r.name}</span>
		</button>
	</Acts>
{/snippet}

<Title
	title="Users"
	lead="Only the people in this list can sign in. The last admin cannot be disabled or deleted."
>
	<button class="control" onclick={() => (editing = 'new')}>Add a user</button>
</Title>
<Listing
	title="Users"
	ask={accounts}
	{cols}
	key={(r) => String(r.id)}
	nothing={find ? `Nobody has "${find}" in the name.` : 'Nobody here.'}
>
	{#snippet filters()}
		<Find label="Find a person" bind:value={find} />
		<Filter label="Show" name="state" options={STATES} />
	{/snippet}
</Listing>
{#if editing}<AccountForm
		account={editing === 'new' ? undefined : editing}
		onclose={() => (editing = null)}
		onadded={(made) => (password = made)}
	/>{/if}
{#if password}<PasswordForm account={password} onclose={() => (password = null)} />{/if}
{#if removing}
	{const r = $derived(removing)}
	<Remove
		name={r.name}
		onclose={() => (removing = null)}
		send={() =>
			api.DELETE('/accounts/{id}', {
				params: { path: { id: r.id }, query: { revision: r.revision } }
			})}
	>
		<p>The name stays in the audit. The dashboards of this person pass to you.</p>
	</Remove>
{/if}

<style>
	p {
		margin: 0;
	}
</style>
