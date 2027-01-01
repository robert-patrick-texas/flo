<script lang="ts">
	/** Every dashboard of every person, and which pages people open. */
	import { api, type Schema } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import Acts from '#lib/admin/Acts.svelte';
	import Badge from '#lib/admin/Badge.svelte';
	import Editor from '#lib/admin/Editor.svelte';
	import Filter from '#lib/admin/Filter.svelte';
	import Find from '#lib/admin/Find.svelte';
	import Listing from '#lib/admin/Listing.svelte';
	import { type OrderOf, shownState, usePages } from '#lib/admin/lists.ts';
	import Remove from '#lib/admin/Remove.svelte';
	import Title from '#lib/admin/Title.svelte';
	import { KEEPERS } from '#lib/admin/words.ts';
	import { count } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import { rooted } from '#lib/root.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import { at } from '#lib/time.ts';

	type Row = Schema['Dashboard'];
	type Order = OrderOf<'/dashboards'>;
	let find = $state('');
	let turning = $state.raw<Row | null>(null);
	let removing = $state.raw<Row | null>(null);
	const dashboards = usePages<Row, Order>(
		() => ['dashboards', 'everyone', find, shownState()],
		(page, signal) =>
			api.GET('/dashboards', {
				params: {
					query: {
						...page,
						find,
						of: 'everyone',
						state: shownState()
					}
				},
				signal
			}),
		'name'
	);
	const use = useGet(
		() => ['page-use'],
		(signal) => api.GET('/page-use', { signal })
	);
	const shared = (r: Row): string =>
		r.builtin ? 'Comes with flo' : r.shared ? 'Shared' : 'Personal';
	const cols: Col<Row, Order>[] = [
		{ id: 'name', name: 'Dashboard', cell: name, sort: (r) => r.name },
		{ id: 'owner', name: 'Owner', text: (r) => r.owner, sort: (r) => r.owner },
		{ id: 'shared', name: 'For', text: shared, sort: shared },
		{
			id: 'opened_at',
			name: 'Last opened',
			whole: true,
			text: (r) => at(r.opened_at),
			sort: (r) => r.opened_at,
			minor: true
		},
		{ id: 'do', name: 'Do', cell: act }
	];
</script>

{#snippet name(r: Row)}
	<a href={rooted(`/dashboards/${r.id}`)}>{r.name}</a>
	{#if !r.enabled}<Badge tone="neutral" text="Disabled" />{/if}
{/snippet}
{#snippet act(r: Row)}
	{#if !r.builtin}<Acts name={r.name} ondelete={() => (removing = r)}>
			<button class="quiet" onclick={() => (turning = r)}>
				{r.enabled ? 'Disable' : 'Enable'}<span class="sr-only"> {r.name}</span>
			</button>
		</Acts>{/if}
{/snippet}

<Title
	title="Dashboards"
	lead="Also the personal ones of other people. The audit keeps each time that an admin opens one of those."
/>
<Listing
	title="Dashboards"
	ask={dashboards}
	{cols}
	key={(r) => String(r.id)}
	nothing={find ? `No dashboard has "${find}" in it.` : 'No dashboard in this list.'}
>
	{#snippet filters()}
		<Find label="Find a dashboard" bind:value={find} />
		<Filter label="Show" name="state" options={KEEPERS} />
	{/snippet}
</Listing>
<div class="use">
	<Panel title="Pages that people open" note="past 30 days" ask={use}>
		{#snippet children(list)}<DataTable
				caption="Pages that people open"
				rows={list.items}
				key={(p) => p.page}
				order="-views"
				height={420}
				cols={[
					{ id: 'page', name: 'Page', text: (p) => p.page, sort: (p) => p.page },
					{
						id: 'views',
						name: 'Opened',
						text: (p) => count(p.views_30_days),
						sort: (p) => p.views_30_days,
						right: true
					},
					{ id: 'last', name: 'Last', text: (p) => p.last, sort: (p) => p.last, right: true }
				]}
				nothing="Nobody opened a page yet."
			/>{/snippet}
	</Panel>
</div>
{#if turning}
	{const r = $derived(turning)}
	<Editor
		title="{r.enabled ? 'Disable' : 'Enable'} {r.name}?"
		main={r.enabled ? 'Disable' : 'Enable'}
		said="{r.name} is {r.enabled ? 'disabled' : 'enabled'}."
		onclose={() => (turning = null)}
		send={(dry_run) =>
			api.PUT('/dashboards/{id}', {
				params: { path: { id: r.id }, query: { revision: r.revision, dry_run } },
				body: { name: r.name, shared: r.shared, content: r.content, enabled: !r.enabled }
			})}
	>
		{#if r.enabled}<p>
				Read-only accounts do not see it any more. People who can change it still do.
			</p>{/if}
	</Editor>
{/if}
{#if removing}
	{const r = $derived(removing)}
	<Remove
		name={r.name}
		onclose={() => (removing = null)}
		send={() =>
			api.DELETE('/dashboards/{id}', {
				params: { path: { id: r.id }, query: { revision: r.revision } }
			})}
	/>
{/if}

<style>
	.use {
		margin-top: 20px;
	}
	p {
		margin: 0;
	}
</style>
