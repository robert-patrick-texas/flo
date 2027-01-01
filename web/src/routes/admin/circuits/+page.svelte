<script lang="ts">
	/** The lines that carry traffic to and from each site. Their rate is what "full" means on every page. */
	import { api, type Schema } from '#lib/api/client.ts';
	import Acts from '#lib/admin/Acts.svelte';
	import Badge from '#lib/admin/Badge.svelte';
	import CircuitForm from '#lib/admin/CircuitForm.svelte';
	import Filter from '#lib/admin/Filter.svelte';
	import Find from '#lib/admin/Find.svelte';
	import Listing from '#lib/admin/Listing.svelte';
	import { type OrderOf, shownState, usePages } from '#lib/admin/lists.ts';
	import Remove from '#lib/admin/Remove.svelte';
	import Title from '#lib/admin/Title.svelte';
	import { KEEPERS } from '#lib/admin/words.ts';
	import { words } from '#lib/format.ts';
	import { linkTo } from '#lib/links.ts';
	import { rooted } from '#lib/root.ts';
	import type { Col } from '#lib/table/DataTable.svelte';

	type Row = Schema['Circuit'];
	type Order = OrderOf<'/circuits'>;
	let find = $state('');
	let editing = $state.raw<Row | 'new' | null>(null);
	let removing = $state.raw<Row | null>(null);
	const circuits = usePages<Row, Order>(
		() => ['circuits', find, shownState()],
		(page, signal) =>
			api.GET('/circuits', {
				params: {
					query: {
						...page,
						find,
						state: shownState()
					}
				},
				signal
			}),
		'name'
	);
	const cols: Col<Row, Order>[] = [
		{ id: 'name', name: 'Circuit', cell: name, sort: (r) => r.name },
		{
			id: 'site',
			name: 'Site',
			text: (r) => r.site?.name ?? 'Not known',
			href: (r) => (r.site ? linkTo(r.site) : undefined),
			sort: (r) => r.site?.name,
			minor: true
		},
		{ id: 'router', name: 'Interface', cell: where, sort: (r) => r.router?.name, minor: true },
		{
			id: 'rate_in',
			name: 'Rate in',
			text: (r) => words(r.rate_in),
			sort: (r) => r.rate_in,
			right: true
		},
		{
			id: 'rate_out',
			name: 'Rate out',
			text: (r) => words(r.rate_out),
			sort: (r) => r.rate_out,
			right: true
		},
		{ id: 'source', name: 'From', text: (r) => r.source, sort: (r) => r.source, minor: true },
		{ id: 'do', name: 'Do', cell: act }
	];
</script>

{#snippet name(r: Row)}
	{r.name}
	{#if !r.enabled}<Badge tone="neutral" text="Disabled" />{/if}
	<small class="second">
		{[r.backup ? 'Backup' : 'Main', r.internet ? 'to the Internet' : '', r.carrier]
			.filter(Boolean)
			.join(', ')}
	</small>
{/snippet}
{#snippet where(r: Row)}
	{#if r.router && r.interface}<a href={rooted(`/admin/routers/${r.router.id}`)}>{r.router.name}</a>
		{r.interface.name}
	{:else}<span class="unset">◆ Not known: its load cannot be shown</span>{/if}
{/snippet}
{#snippet act(r: Row)}<Acts
		name={r.name}
		onchange={() => (editing = r)}
		ondelete={() => (removing = r)}
	/>{/snippet}

<Title
	title="Circuits"
	lead="The lines of each site. A page says how full a line is by the rate that you give here."
>
	<button class="control" onclick={() => (editing = 'new')}>Add a circuit</button>
</Title>
<Listing
	title="Circuits"
	ask={circuits}
	{cols}
	key={(r) => String(r.id)}
	nothing={find ? `No circuit has "${find}" in it.` : 'No circuit yet. Add one, or import a file.'}
>
	{#snippet filters()}
		<Find label="Find a circuit" bind:value={find} />
		<Filter label="Show" name="state" options={KEEPERS} />
		<a class="quiet" href={rooted('/admin/imports?kind=circuits')}>Import a file</a>
	{/snippet}
</Listing>
{#if editing}<CircuitForm
		circuit={editing === 'new' ? undefined : editing}
		onclose={() => (editing = null)}
	/>{/if}
{#if removing}
	{const r = $derived(removing)}
	<Remove
		name={r.name}
		onclose={() => (removing = null)}
		send={() =>
			api.DELETE('/circuits/{id}', {
				params: { path: { id: r.id }, query: { revision: r.revision } }
			})}
	/>
{/if}

<style>
	.unset {
		color: var(--ink-attention);
	}
</style>
