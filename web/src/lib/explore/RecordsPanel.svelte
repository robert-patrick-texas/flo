<script lang="ts">
	/** The flow records behind a chart, as each router sent them. */
	import { api, type Schema } from '../api/client.ts';
	import { viewFor } from '../api/view.ts';
	import { count, words } from '../format.ts';
	import { focus } from '../state/focus.svelte.ts';
	import type { Col } from '../table/DataTable.svelte';
	import { day, clock } from '../time.ts';
	import Choice from './Choice.svelte';
	import EndCell from './EndCell.svelte';
	import { oneOf } from './fields.ts';
	import PinButton from '../frame/PinButton.svelte';
	import ListPanel from './ListPanel.svelte';
	import { usePages } from './pages.svelte.ts';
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
	let open = $state<Flow | null>(null);
	const at = (text: string): string => {
		const t = Date.parse(text);
		return `${day(t)}, ${clock(t)}:${text.slice(17, 19)}`;
	};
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

<ListPanel
	title="Flow records"
	note="As the routers sent them"
	height={680}
	pages={flows}
	file={{ flows: body }}
	{cols}
	stays={view !== usual}
	nothing="No such flow record in this period."
>
	{#snippet tools()}
		<PinButton
			title="Flow records"
			source="listFlows"
			ask={() => ({ ...body })}
			info={flows.data?.pages[0]?.info}
		/>
	{/snippet}
	{#snippet above()}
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
	{/snippet}
</ListPanel>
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
		color: var(--ink-muted);
		font-size: 12.5px;
	}
	small {
		display: block;
		color: var(--ink-muted);
		font-size: 12px;
	}
	.quiet {
		margin-left: -6px;
		font-variant-numeric: tabular-nums;
	}
</style>
