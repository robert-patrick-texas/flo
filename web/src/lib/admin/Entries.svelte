<script lang="ts">
	/** What each source says about a range, before the ranking picks one. Only those of flo itself can be changed here. */
	import { api, type Schema } from '../api/client.ts';
	import { focus } from '../state/focus.svelte.ts';
	import type { Col } from '../table/DataTable.svelte';
	import { saveCsv } from '../api/file.ts';
	import Acts from './Acts.svelte';
	import EntryForm from './EntryForm.svelte';
	import Filter from './Filter.svelte';
	import Find from './Find.svelte';
	import Listing from './Listing.svelte';
	import { addressOrder, type OrderOf, usePages } from './lists.ts';
	import Remove from './Remove.svelte';

	let { adding = $bindable(false) }: { adding?: boolean } = $props();
	type Row = Schema['RangeEntry'];
	type Order = OrderOf<'/range-entries'>;
	let find = $state('');
	let editing = $state.raw<Row | null>(null);
	let removing = $state.raw<Row | null>(null);
	const over = $derived(focus.option('overrule') === '1');
	const entries = usePages<Row, Order>(
		() => ['range-entries', find, over],
		(page, signal) =>
			api.GET('/range-entries', {
				params: { query: { ...page, find, ...(over ? { overrule: true } : {}) } },
				signal
			}),
		''
	);
	/** A link from the page Data quality brings the range that nobody knows. */
	const asked = $derived(focus.option('add') ?? '');
	function added(): void {
		adding = false;
		if (asked) focus.setOption('add', null);
	}
	const says = (r: Row): string =>
		[
			r.site && `site ${r.site}`,
			r.organization && `organization ${r.organization}`,
			r.scope && `scope ${r.scope}`,
			r.class && `class ${r.class}`,
			r.function && `use ${r.function}`,
			...Object.entries(r.tags ?? {}).map(([k, v]) => `${k}=${String(v)}`)
		]
			.filter(Boolean)
			.join(', ') || 'Nothing';
	const cols: Col<Row, Order>[] = [
		{ id: 'prefix', name: 'Range', text: (r) => r.prefix, sort: (r) => addressOrder(r.prefix) },
		{ id: 'says', name: 'Says', cell: what },
		{ id: 'source', name: 'Source', cell: source, sort: (r) => r.source.name },
		{
			id: 'expires',
			name: 'Ends on',
			text: (r) => r.expires ?? 'No end',
			sort: (r) => r.expires,
			minor: true
		},
		{
			id: 'updated_by',
			name: 'Changed by',
			text: (r) => r.updated_by ?? '',
			sort: (r) => r.updated_by,
			minor: true
		},
		{ id: 'do', name: 'Do', cell: act }
	];
</script>

{#snippet what(r: Row)}
	{says(r)}
	{#if r.overrule === 'fields'}<small class="second">
			Wins over smaller ranges, for these fields
		</small>{/if}
	{#if r.overrule === 'all'}<small class="second">Hides all that smaller ranges say</small>{/if}
	{#if r.reason}<small class="second">{r.reason}</small>{/if}
{/snippet}
{#snippet source(r: Row)}{r.source.name}{#if r.origin}<small class="second">
			{r.origin}
		</small>{/if}{/snippet}
<!-- The detail of a source is its kind. Rows of a CSV file and edits are flo's own. -->
{#snippet act(r: Row)}
	{#if r.source.detail === 'csv'}<Acts
			name={r.prefix}
			onchange={() => (editing = r)}
			ondelete={() => (removing = r)}
		/>{:else}<span class="there">Change it at its source</span>{/if}
{/snippet}

<Listing
	title="Entries"
	ask={entries}
	{cols}
	key={(r) => String(r.id)}
	nothing={find
		? `No entry has "${find}" in it.`
		: 'No entry yet. Add one, import a file, or add a source.'}
>
	{#snippet filters()}
		<Find label="Find a range" bind:value={find} />
		<Filter
			label="Only"
			name="overrule"
			options={[
				{ value: '', name: 'All of them' },
				{ value: '1', name: 'Those that win over smaller ranges' }
			]}
		/>
		<button class="quiet" onclick={() => saveCsv('ranges')}>Save as CSV</button>
	{/snippet}
</Listing>
{#if adding || asked}<EntryForm prefix={asked} onclose={added} />{/if}
{#if editing}<EntryForm entry={editing} onclose={() => (editing = null)} />{/if}
{#if removing}
	{const r = $derived(removing)}
	<Remove
		name={r.prefix}
		onclose={() => (removing = null)}
		send={() =>
			api.DELETE('/range-entries/{id}', {
				params: { path: { id: r.id }, query: { revision: r.revision } }
			})}
	>
		<p>Then the range is what the next source or the range around it says.</p>
	</Remove>
{/if}

<style>
	.there {
		color: var(--ink-muted);
	}
	p {
		margin: 0;
	}
</style>
