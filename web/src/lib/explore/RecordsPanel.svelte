<script lang="ts">
	/** The flow records behind a chart, as each router sent them. */
	import { api, type Schema } from '../api/client.ts';
	import { exportAll } from '../ask/exports.ts';
	import { viewFor } from '../api/view.ts';
	import { count, words } from '../format.ts';
	import Panel from '../frame/Panel.svelte';
	import { focus } from '../state/focus.svelte.ts';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import { day, clock, period } from '../time.ts';
	import Choice from './Choice.svelte';
	import EndCell from './EndCell.svelte';
	import { oneOf } from './fields.ts';
	import { MOST_PAGES, usePages } from './pages.svelte.ts';
	import RecordDetail from './RecordDetail.svelte';
	import { MARKS, ORDERS, VIEWS } from './records.ts';
	import { phone } from './screen.ts';

	type Flow = Schema['FlowRecord'];
	/** As the other pages: once a router is chosen, what it saw. */
	const usual = $derived(viewFor('counted', focus.terms));
	/** The view of interfaces needs to know which ones. */
	const views = $derived(VIEWS.filter((v) => v.id !== 'interface' || usual === 'interface'));
	const view = $derived(oneOf(views, focus.option('view'), usual).id);
	const order = $derived(oneOf(ORDERS, focus.option('order'), 'newest').id);
	const body = $derived.by((): Schema['FlowQuery'] => ({
		...focus.ask(),
		view,
		order,
		limit: 100
	}));
	const flows = usePages(
		'flows',
		() => body,
		(cursor, signal) =>
			api.POST('/flows', { body: { ...body, ...(cursor ? { cursor } : {}) }, signal })
	);
	const first = $derived(flows.data?.pages[0]);
	const rows = $derived(flows.data?.pages.flatMap((p) => p.items) ?? []);
	let open = $state<Flow | null>(null);
	const at = (text: string): string => {
		const t = Date.parse(text);
		return `${day(t)}, ${clock(t)}:${text.slice(17, 19)}`;
	};
	/** The server orders the list. Sorting the rows that happen to be here would look like the order of all of them. */
	const wide: Col<Flow>[] = [
		{ id: 'start', name: 'Began', cell: began },
		{ id: 'src', name: 'From', cell: source },
		{ id: 'dst', name: 'To', cell: target },
		{
			id: 'app',
			name: 'Application',
			text: (f) => `${f.category.name}, ${f.protocol_name}`,
			minor: true
		},
		{ id: 'bytes', name: 'Bytes', text: (f) => words(f.bytes, 'bytes'), right: true },
		{ id: 'packets', name: 'Packets', text: (f) => count(f.packets), right: true, minor: true },
		{ id: 'router', name: 'Router', cell: router, minor: true },
		{ id: 'mark', name: 'Counts', text: (f) => MARKS[f.mark], minor: true }
	];
	const narrowed: Col<Flow>[] = [
		{ id: 'ends', name: 'Began, from, and to', cell: ends },
		...wide.filter((c) => c.id === 'bytes')
	];
	const cols = $derived(phone.current ? narrowed : wide);
	const keys = $derived(new Map(rows.map((r, i) => [r, String(i)])));
</script>

{#snippet began(f: Flow)}
	<button class="quiet" title="Show all of this record" onclick={() => (open = f)}>
		{at(f.start)}
	</button>
{/snippet}
{#snippet source(f: Flow)}<EndCell end={f.src} />{/snippet}
{#snippet target(f: Flow)}<EndCell end={f.dst} />{/snippet}
{#snippet ends(f: Flow)}
	{@render began(f)}<EndCell end={f.src} /><EndCell end={f.dst} />
{/snippet}
{#snippet router(f: Flow)}
	{f.router.name}<small>{f.in_interface.name} to {f.out_interface.name}</small>
{/snippet}

<Panel
	title="Flow records"
	note="As the routers sent them"
	height={420}
	ask={flows}
	empty={() => rows.length === 0}
>
	{#snippet tools()}
		<button class="control small" onclick={() => void exportAll({ flows: body })}>
			Save all as CSV
		</button>
	{/snippet}
	<div class="choices">
		<Choice
			label="Which"
			options={views}
			value={view}
			onchoose={(v) => focus.setOption('view', v === usual ? null : v)}
		/>
		<Choice
			label="Order"
			options={ORDERS}
			value={order}
			onchoose={(o) => focus.setOption('order', o === 'newest' ? null : o)}
		/>
		{#if view === 'all'}
			<p>One flow can stand here several times, once for each router. Never add these rows up.</p>
		{/if}
	</div>
	<DataTable
		caption="List of flow records"
		{cols}
		{rows}
		key={(f) => keys.get(f) ?? ''}
		height={680}
	/>
	<p>
		{count(rows.length)} shown{#if first}, of {period(
				Date.parse(first.info.from),
				Date.parse(first.info.to)
			)}{/if}.
		{#if flows.hasNextPage}
			<button
				class="quiet"
				aria-disabled={flows.isFetchingNextPage}
				onclick={() => flows.isFetchingNextPage || void flows.fetchNextPage()}
			>
				{flows.isFetchingNextPage ? 'Loading more' : 'Show more'}
			</button>
		{:else if (flows.data?.pages.length ?? 0) >= MOST_PAGES}
			The list ends here. Select less, or save all of them.
		{/if}
	</p>
</Panel>
{#if open}<RecordDetail flow={open} onclose={() => (open = null)} />{/if}

<style>
	.choices {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 6px 18px;
		margin-bottom: 8px;
	}
	p {
		margin: 0;
		padding-top: 8px;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
	.choices p {
		padding: 0;
	}
	small {
		display: block;
		color: var(--ink-muted);
		font-size: 12px;
	}
	.small {
		height: max(28px, var(--touch));
		font-size: 13px;
	}
	.quiet {
		margin-left: -6px;
		font-variant-numeric: tabular-nums;
	}
</style>
