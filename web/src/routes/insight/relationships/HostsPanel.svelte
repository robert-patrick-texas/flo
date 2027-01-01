<script lang="ts">
	/** The graph of the opened hosts, the list of all hosts in it, and below them since when they talk. Everything that the picture can do, the list can do too. */
	import type { Snippet } from 'svelte';
	import { api, type Schema } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import { canOpen, linkWords, nameIn, SHAPES } from '#lib/charts/graph/draw.ts';
	import HostGraph from '#lib/charts/graph/HostGraph.svelte';
	import ChartPanel from '#lib/explore/ChartPanel.svelte';
	import { plural, words } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import { pageOf } from '#lib/entity/open.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { notices } from '#lib/state/notices.svelte.ts';
	import OneWay from './OneWay.svelte';
	import PairHours from './PairHours.svelte';
	import PairsPanel from './PairsPanel.svelte';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import type { Numbers } from '#lib/table/numbers.ts';

	type Graph = Schema['Graph'];
	type Node = Schema['GraphNode'];
	let { roots, views }: { roots: string[]; views: Snippet } = $props();
	const MOST_OPEN = 20;
	const STEPS = [6, 12, 25, 50];
	/** Those that were opened here. They are no part of the selection: the other charts stay with the host that was chosen. */
	let opened = $state<string[]>([]);
	let limit = $state(12);
	const body = $derived.by((): Schema['GraphQuery'] => {
		const { selection, time } = focus.ask('host');
		return { ...(selection ? { selection } : {}), time, open: [...roots, ...opened], limit };
	});
	const graph = useGet(
		() => ['graph', body],
		(signal) => api.POST('/relations/graph', { body, signal })
	);
	const first = $derived(graph.data?.nodes[0]);

	function open(n: Node): void {
		if (roots.length + opened.length >= MOST_OPEN)
			notices.say(`The graph has ${MOST_OPEN} opened hosts at most. Close one first.`, {
				bad: true
			});
		else opened = [...opened, n.id];
	}
	const close = (n: Node): void => {
		opened = opened.filter((id) => id !== n.id);
	};
	function more(): void {
		const next = STEPS.find((s) => s > limit);
		if (next) limit = next;
		else
			notices.say(
				`The graph shows ${limit} neighbors of a host at most. Select less to see the others.`
			);
	}
	const isRoot = (n: Node): boolean => roots.includes(n.id);
	function pick(n: Node): void {
		if (n.role === 'rest') more();
		else if (canOpen(n)) open(n);
		else if (!isRoot(n)) close(n);
	}
	const started = (l: Schema['GraphLink'], g: Graph): string =>
		l.initiator === 'unknown' ? 'not known' : nameIn(g)(l.initiator === 'from' ? l.from : l.to);
	const numbers = (g: Graph): Numbers => ({
		columns: [
			{ name: 'Host' },
			{ name: 'The other end' },
			{ name: 'Sent', measure: 'bytes' },
			{ name: 'Received', measure: 'bytes' },
			{ name: 'Largest application' },
			{ name: 'Started by' }
		],
		rows: g.links.map((l) => ({
			cells: [
				nameIn(g)(l.from),
				nameIn(g)(l.to),
				l.sent,
				l.received,
				l.category?.name ?? '',
				l.category ? started(l, g) : ''
			]
		}))
	});
	const cols: Col<Node>[] = [
		{ id: 'name', name: 'Host', cell: name, sort: (n) => n.name },
		{
			id: 'site',
			name: 'Site',
			text: (n) => n.site?.name ?? '',
			href: (n) => n.site && pageOf(n.site),
			sort: (n) => n.site?.name ?? ''
		},
		{
			id: 'role',
			name: 'Role',
			text: (n) => SHAPES[n.role].word,
			sort: (n) => n.role,
			minor: true
		},
		{
			id: 'bytes',
			name: 'Volume',
			text: (n) => words(n.bytes, 'bytes'),
			sort: (n) => n.bytes,
			right: true
		},
		{ id: 'act', name: '', cell: act }
	];
</script>

{#snippet name(n: Node)}
	{#if n.open}<b>{n.name}</b>{:else}{n.name}{/if}{#if n.name !== n.id && n.role !== 'rest'}
		<small class="second">{n.id}</small>{/if}
{/snippet}
{#snippet act(n: Node)}
	{#if n.role === 'rest'}
		{#if limit < (STEPS.at(-1) ?? 0)}<button class="control" onclick={more}>Show more</button>{/if}
	{:else if canOpen(n)}
		<button class="control" onclick={() => open(n)}>
			Open<span class="sr-only"> {n.name}</span>
		</button>
	{:else if !isRoot(n)}
		<button class="control" onclick={() => close(n)}>
			Close<span class="sr-only"> {n.name}</span>
		</button>
	{/if}
{/snippet}

<h1 class={{ old: graph.isPlaceholderData }} tabindex="-1">
	{#if graph.error}The graph has no answer
	{:else if first}
		{first.name} talks to {plural(
			(graph.data?.links.filter((l) => l.category && [l.from, l.to].includes(first.id)).length ??
				0) + first.more,
			'host'
		)}
	{:else}&nbsp;{/if}
</h1>
<p class="lead">
	{#if first}{words(first.bytes, 'bytes')} in all.{/if} What two neighbors do with each other shows when
	one of them is open.
	<OneWay what="graph" />
</p>
{@render views()}
<div class="grid">
	<ChartPanel
		title="Who talks to whom"
		span={8}
		height={680}
		ask={graph}
		steps={STEPS}
		bind:step={limit}
		stepNames={['Fewer neighbors', 'More neighbors']}
		empty={(g) => g.links.length === 0}
		table={numbers}
	>
		{#snippet children(g)}
			<HostGraph
				graph={g}
				label={`${plural(g.nodes.filter((n) => n.open).length, 'opened host')} with ${plural(g.links.length, 'link')}. ${g.links
					.slice(0, 5)
					.map((l) => linkWords(l, nameIn(g)))
					.join('. ')}`}
				onpick={pick}
			/>
		{/snippet}
	</ChartPanel>
	<Panel title="The hosts in it" span={4} height={680} ask={graph}>
		{#snippet children(g)}
			<DataTable
				caption="The hosts in the graph"
				{cols}
				rows={g.nodes}
				key={(n) => n.id}
				height={700}
			/>
		{/snippet}
	</Panel>
	{#if focus.picked('far.host').length > 0}<PairHours />{/if}
	<PairsPanel />
</div>

<style>
	.lead {
		margin-bottom: 16px;
	}
	.old {
		opacity: 0.55;
	}
	.control {
		height: max(24px, var(--touch));
		padding: 0 8px;
		font-size: 12.5px;
	}
</style>
