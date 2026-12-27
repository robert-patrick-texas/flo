<script lang="ts">
	/** Keys for programs and wall screens. */
	import { api, type Schema } from '#lib/api/client.ts';
	import { ROLE_NAME } from '#lib/admin/accounts.ts';
	import Badge from '#lib/admin/Badge.svelte';
	import Listing from '#lib/admin/Listing.svelte';
	import { usePages } from '#lib/admin/lists.ts';
	import Remove from '#lib/admin/Remove.svelte';
	import Secret from '#lib/admin/Secret.svelte';
	import Title from '#lib/admin/Title.svelte';
	import TokenForm from '#lib/admin/TokenForm.svelte';
	import { at } from '#lib/admin/words.ts';
	import type { Col } from '#lib/table/DataTable.svelte';
	import { DAY, length } from '#lib/time.ts';

	type Row = Schema['Token'];
	let making = $state(false);
	let made = $state.raw<Schema['NewToken'] | null>(null);
	let removing = $state.raw<Row | null>(null);
	const tokens = usePages(
		() => ['tokens'],
		(_, signal) => api.GET('/tokens', { signal })
	);
	const SOON = 14 * DAY;
	const left = (r: Row): number => Date.parse(r.expires_at) - Date.now();
	const cols: Col<Row>[] = [
		{ id: 'name', name: 'Token', cell: name, sort: (r) => r.name },
		{ id: 'role', name: 'Role', text: (r) => ROLE_NAME[r.role], sort: (r) => r.role },
		{ id: 'ends', name: 'Ends', cell: ends, sort: (r) => r.expires_at },
		{
			id: 'used',
			name: 'Last used',
			text: (r) => at(r.last_used_at),
			sort: (r) => r.last_used_at,
			minor: true
		},
		{
			id: 'by',
			name: 'Made by',
			text: (r) => r.created_by,
			sort: (r) => r.created_by,
			minor: true
		},
		{ id: 'do', name: 'Do', cell: act }
	];
</script>

{#snippet name(r: Row)}
	{r.name}
	<small>
		{r.kind === 'display' ? `Wall screen${r.dashboard ? `: ${r.dashboard.name}` : ''}` : 'Program'}
	</small>
{/snippet}
{#snippet ends(r: Row)}
	{at(r.expires_at)}
	{#if left(r) <= 0}<Badge tone="neutral" text="Ended" />
	{:else if left(r) < SOON}<Badge tone="attention" text="In {length(left(r) / 1000)}" />{/if}
{/snippet}
{#snippet act(r: Row)}<button class="quiet" onclick={() => (removing = r)}>
		End<span class="sr-only"> {r.name}</span>
	</button>{/snippet}

<Title
	title="Tokens"
	lead="A program or a wall screen signs in with a token. A token works on when the person who made it is gone."
>
	<button class="control" onclick={() => (making = true)}>Make a token</button>
</Title>
<Listing
	title="Tokens"
	ask={tokens}
	{cols}
	key={(r) => String(r.id)}
	order="name"
	nothing="No token yet."
/>
{#if making}<TokenForm onclose={() => (making = false)} onmade={(t) => (made = t)} />{/if}
{#if made}<Secret {made} onclose={() => (made = null)} />{/if}
{#if removing}
	{const r = $derived(removing)}
	<Remove
		name={r.name}
		main="End"
		said="{r.name} works no more."
		onclose={() => (removing = null)}
		send={() => api.DELETE('/tokens/{id}', { params: { path: { id: r.id } } })}
	>
		<p>What uses it stops at once. It cannot come back: make a new one.</p>
	</Remove>
{/if}

<style>
	small {
		display: block;
		color: var(--ink-muted);
	}
	p {
		margin: 0;
	}
</style>
