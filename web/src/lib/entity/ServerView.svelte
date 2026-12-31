<script lang="ts">
	/** The page of a server, for one address or for all addresses of an enterprise server: who uses it, what it needs, and what an outage would touch (R-21). */
	import type { Snippet } from 'svelte';
	import type { Schema } from '../api/client.ts';
	import type { Asked } from '../ask/ask.ts';
	import RankBars from '../charts/RankBars.svelte';
	import { explore } from '../explore/choices.ts';
	import ConversationsPanel from '../explore/ConversationsPanel.svelte';
	import { pickOf } from '../explore/pick.ts';
	import RankPanel from '../explore/RankPanel.svelte';
	import TrafficPanel from '../explore/TrafficPanel.svelte';
	import { percent, plural, sum, words } from '../format.ts';
	import Panel from '../frame/Panel.svelte';
	import Partial from '../frame/Partial.svelte';
	import Said from '../frame/Said.svelte';
	import { focus } from '../state/focus.svelte.ts';
	import type { Numbers } from '../table/numbers.ts';
	import Needs from './Needs.svelte';
	import { pageOf } from './open.ts';
	import Uses from './Uses.svelte';

	type Figures = Schema['ServerFigures'];
	interface Props {
		name: string;
		ask: Asked<Figures>;
		/** What it is. */
		card: Snippet;
		/** Below the headline: what somebody should look at. */
		says?: Snippet;
	}
	let { name, ask, card, says }: Props = $props();
	const s = $derived(ask.data);
	/** What it did with the servers that it needs. The API gives the largest of these. */
	const own = $derived.by((): string => {
		const bytes = sum(s?.needs.map((n) => n.bytes) ?? []);
		return bytes ? `${s?.more_needs ? 'at least ' : ''}${words(bytes, 'bytes')}` : '';
	});
	const SHOWN = 14;
	const ofSites = (a: Figures): Numbers => ({
		columns: [
			{ name: 'Site' },
			{ name: 'Hosts', measure: 'hosts' },
			{ name: 'Traffic', measure: 'bytes' },
			{ name: 'Last used', time: true }
		],
		rows: a.sites.map((x) => ({
			cells: [x.site.name, x.clients, x.bytes, Date.parse(x.last)],
			href: pageOf(x.site)
		}))
	});
	/** Most hosts first: they are who would call. */
	const bars = (a: Figures) =>
		a.sites
			.toSorted((x, y) => y.clients - x.clients)
			.slice(0, SHOWN)
			.map((x) => ({ id: x.site.id, name: x.site.name, in: x.clients, out: undefined }));
</script>

<div class="top">
	<h1>
		<span class="of">{name}:</span>
		{#if ask.error}no answer{:else if s}{s.outage}{/if}
	</h1>
	<p class="lead">
		{#if s && !s.bytes && own}
			An outage would stop what it began itself: {own} in this period. The lists say with whom.
		{:else if s?.bytes}
			An outage would stop what they did with it: {words(s.bytes, 'bytes')} in this period{own
				? `, and what it began itself: ${own}`
				: ''}. The lists say who, from where, and for what.
		{:else}The lists say who uses it, from where, and for what.{/if}
	</p>
	{@render says?.()}
</div>
<Partial info={s?.info} />
<div class="grid">
	<Panel
		title="Who uses it, by site"
		note="Different hosts"
		span={5}
		height={300}
		{ask}
		table={ofSites}
	>
		{#snippet children(a)}
			{#if a.sites.length === 0}
				<Said nothing="Nobody was seen to use it." height={260} />
			{:else}
				<RankBars
					rows={bars(a)}
					measure="hosts"
					single
					picked={focus.picked('far.site')}
					onpick={pickOf('far.site')}
					href={(id) => pageOf(a.sites.find((x) => x.site.id === id)?.site)}
					rest={a.sites.length > SHOWN
						? `${plural(a.sites.length - SHOWN, 'more site')}. The table has them all`
						: undefined}
				/>
			{/if}
		{/snippet}
	</Panel>
	<Panel title="What it offers" span={7} height={300} {ask}>
		{#snippet children(a)}
			<Uses rows={a.services} more={a.more_services} unstarted={null} />
		{/snippet}
	</Panel>
	<Panel
		title="What it needs to work"
		note="Conversations that it began itself"
		span={8}
		height={300}
		{ask}
	>
		{#snippet children(a)}
			<Needs
				caption="Servers that it uses"
				rows={a.needs}
				nothing="It was not seen to use another server."
				height={560}
			/>
			{#if a.more_needs}<p>
					These are the {a.needs.length} with the most traffic. There are more.
				</p>{/if}
			{#if a.unstarted}
				<p>
					Nobody knows who started {percent(a.unstarted)} of its traffic. That is in no list here.
				</p>
			{/if}
		{/snippet}
	</Panel>
	<div class="stack">
		{@render card()}
		<RankPanel title="Busiest at the other end" field="far.host" name="Host" height={260} />
	</div>
	<TrafficPanel span={12} height={300} full={explore('/time')} />
	<ConversationsPanel height={480} />
</div>

<style>
	.top {
		min-height: 88px;
		margin-bottom: 20px;
	}
	.top h1 {
		min-height: 44px;
	}
	p:not(.lead) {
		margin: 8px 0 0;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
</style>
