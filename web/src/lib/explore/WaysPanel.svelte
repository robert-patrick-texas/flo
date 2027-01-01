<script lang="ts">
	/**
	 * By which gateway traffic with outside leaves and comes back, and which site goes by which. A site with a line of its own is a gateway
	 * too. Each direction goes by its own way, so this shows both, whatever direction the page is about.
	 */
	import { useAnswer, type Asked, type Question } from '../ask/ask.ts';
	import type { Cell } from '../csv.ts';
	import { pageOf } from '../entity/open.ts';
	import { count, words, type Value } from '../format.ts';
	import Panel from '../frame/Panel.svelte';
	import { recordsOf } from '../frame/periods.ts';
	import { focus } from '../state/focus.svelte.ts';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import { clock, ofToday, when } from '../time.ts';
	import { watch } from './pages.svelte.ts';
	import {
		byGateway,
		byHosts,
		bySite,
		fromInside,
		gatesOf,
		hasWays,
		isLong,
		ofGates,
		ownsPage,
		sitesOf,
		still,
		unseen,
		type Gate
	} from './ways.ts';
	import { ofSites, overTime, siteWays, type SiteWays } from './siteWays.ts';

	interface Props {
		/** The address outside that the page is about, if it is about one. */
		outside?: string;
		/** The selection can be about the inside alone. Then the answer is empty, and the panels stay away. */
		perhaps?: boolean;
	}
	let { outside, perhaps = false }: Props = $props();
	const there = $derived(hasWays(focus.terms));
	const selection = $derived(fromInside(focus.terms, outside));
	/** The top of the page then counts for the outside, so its in is the out here. */
	const reversed = $derived(ownsPage(focus.terms, outside));
	/** The long question that a person asked, and its times. Another selection or period is another one. */
	let wanted = $state<{ of: string; time: Question['time'] }>();
	const long = $derived(there && isLong(selection, focus.time));
	const now = $derived(JSON.stringify([selection, focus.time]));
	const waits = $derived(long && wanted?.of !== now);
	const asks = $derived(there && !waits);
	const time = $derived(long && wanted ? wanted.time : focus.time);
	const question = $derived(byGateway(selection, time));
	const which = $derived(bySite(selection, time));
	const gateways = useAnswer(() => (asks ? question : null));
	// Each one reads flow records, and the rest of the page waits in the same line. So they go one after the other.
	const sites = useAnswer(() => (asks && done(gateways) ? which : null));
	const series = useAnswer(() =>
		asks && sites.data && done(sites) ? overTime(selection, time, sites.data) : null
	);
	const hosts = useAnswer(() => (asks && done(sites) ? byHosts(selection, time) : null));
	watch(gateways, sites, hosts, series);

	/** Whether the answer to the question of now is here, or none will come. */
	function done(q: Asked<unknown>): boolean {
		return q.error !== null || (q.data !== undefined && !q.isPlaceholderData);
	}
	/** An old answer stays while the next one loads, and its numbers belong to other traffic. */
	const fresh = <T,>(q: Asked<T>): T | undefined => (done(q) ? q.data : undefined);
	const shown = $derived(
		asks && (!perhaps || long || gateways.error !== null || (fresh(gateways)?.rows.length ?? 0) > 0)
	);
	/** A panel that asks nothing, in the same frame as the others. */
	const said: Asked<string> = $derived({
		data: `flo reads ${recordsOf(focus.time)} for this. It can take a minute.`,
		error: null,
		isFetching: false,
		isPlaceholderData: false,
		refetch: () => undefined
	});
	const gates = $derived(gateways.data ? gatesOf(gateways.data, fresh(sites), fresh(hosts)) : []);
	const most = $derived(Math.max(1, ...gates.flatMap((g) => [g.out ?? 0, g.in ?? 0])));
	const left = $derived(gateways.data ? unseen(gateways.data) : null);
	const at = $derived.by(() => {
		const info = sites.data?.info;
		const span = info ? Date.parse(info.to) - Date.parse(info.from) : 0;
		return (t: number): string => (ofToday(t, span) ? clock(t) : when(t));
	});
	const rows = $derived(sites.data ? siteWays(sites.data, fresh(series), at) : []);

	const known = (n: Cell): string =>
		n === undefined ? '…' : typeof n === 'number' ? count(n) : (n ?? 'not known');
	const cols: Col<Gate>[] = [
		{ id: 'gateway', name: 'Gateway', cell: gateway, sort: (g) => g.name },
		{ id: 'traffic', name: 'Traffic', cell: traffic, sort: (g) => (g.out ?? 0) + (g.in ?? 0) },
		{
			id: 'sites',
			name: 'Sites',
			text: (g) => known(sitesOf(g)),
			sort: (g) => g.sites,
			right: true
		},
		{ id: 'hosts', name: 'Hosts', text: (g) => known(g.hosts), sort: (g) => g.hosts, right: true },
		{ id: 'seen', name: 'Seen outside as', cell: seen, minor: true }
	];
	const ways: Col<SiteWays>[] = [
		{
			id: 'site',
			name: 'Site',
			text: (s) => s.name,
			href: (s) => pageOf({ kind: 'site', id: s.id }),
			sort: (s) => s.name
		},
		{ id: 'out', name: 'Out', text: (s) => s.out },
		{ id: 'in', name: 'In', text: (s) => s.in },
		{ id: 'says', name: 'What stands out', cell: says }
	];
</script>

{#snippet gateway(g: Gate)}
	<a href={pageOf({ kind: 'site', id: g.id })}>{g.name}</a>
	{#if g.detail}<small class="second">{g.detail}</small>{/if}
{/snippet}
{#snippet bar(name: string, value: Value, kind: string)}
	<span class="name">{name}</span>
	<span class="track" aria-hidden="true">
		<i class={kind} style:width="{((value ?? 0) / most) * 100}%"></i>
	</span>
	<b>{words(value, 'bytes')}</b>
{/snippet}
{#snippet traffic(g: Gate)}
	<div class="bars">
		{@render bar('Out', g.out, 'out')}
		{@render bar('In', g.in, 'in')}
	</div>
{/snippet}
{#snippet seen(g: Gate)}
	{#each g.seen as address (address)}<div>{address}</div>{:else}<span class="none">not seen</span>
	{/each}
{/snippet}
{#snippet says(s: SiteWays)}
	<span class={{ look: s.look }}>
		{#if s.look}<span aria-hidden="true">▲&nbsp;</span>{/if}{s.says}
	</span>
{/snippet}

{#if waits}
	<Panel title="Ways" note="By gateway" ask={said}>
		{#snippet children(text)}
			<div class="wait">
				<p>{text}</p>
				<button class="control" onclick={() => (wanted = { of: now, time: still(focus.time) })}>
					Show the ways
				</button>
			</div>
		{/snippet}
	</Panel>
{:else if shown}
	<Panel
		title="Ways"
		note="By gateway"
		span={7}
		height={240}
		ask={gateways}
		{question}
		table={() => ofGates(gates)}
		empty={(a) => a.rows.length === 0}
	>
		{#snippet children(a)}
			<DataTable
				caption="The gateways and what goes by each"
				{cols}
				rows={gates}
				key={(g) => g.id}
				height={480}
				nothing="No router at a firewall saw this traffic."
			/>
			{#if reversed}
				<p>
					Out left your network. The top of the page counts for the outside, so it calls that In.
				</p>
			{/if}
			{#if left}
				<p>
					Not seen: {words(left.out, 'bytes')} out, {words(left.in, 'bytes')} in. No router at a firewall
					saw it pass, or its records do not say it.
				</p>
			{/if}
			{#if a.rest.count > 0}<p>The list has the {count(gates.length)} busiest gateways.</p>{/if}
		{/snippet}
	</Panel>
	<Panel
		title="Site by gateway"
		note="Those to look at first"
		span={5}
		height={240}
		ask={sites}
		question={which}
		table={() => ofSites(rows)}
		empty={(a) => a.rows.length === 0}
	>
		{#snippet children(a)}
			<DataTable
				caption="By which gateway each site goes"
				cols={ways}
				{rows}
				key={(s) => s.id}
				first={8}
				height={480}
			/>
			{#if rows.some((s) => s.look)}
				<p>
					Out by one gateway and in by another is not a fault. But a firewall that watches
					connections can drop such traffic.
				</p>
			{/if}
			{#if a.rest.count > 0}<p>Sites with little traffic are left out.</p>{/if}
		{/snippet}
	</Panel>
{/if}

<style>
	.bars {
		display: grid;
		grid-template-columns: auto minmax(60px, 1fr) auto;
		gap: 2px 10px;
		align-items: center;
		min-width: 190px;
	}
	.name,
	.none {
		color: var(--ink-muted);
	}
	.track {
		height: 8px;
	}
	i {
		display: block;
		min-width: 1px;
		height: 100%;
		border-radius: 0 2px 2px 0;
		background: var(--flow-in);
	}
	.out {
		background: var(--flow-out);
	}
	b {
		font-weight: 600;
		font-variant-numeric: tabular-nums;
		text-align: right;
	}
	.look {
		color: var(--ink-attention);
	}
	.wait {
		display: grid;
		justify-items: center;
		gap: 12px;
		padding: 14px 16px 24px;
	}
	p {
		margin: 10px 0 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
</style>
