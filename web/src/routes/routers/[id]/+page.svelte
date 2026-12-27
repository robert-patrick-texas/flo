<script lang="ts">
	/** One router: how it does, what it sends, what passes through it, and what happened to it. */
	import { page } from '$app/state';
	import RouterReport from '#lib/admin/RouterReport.svelte';
	import Tiles from '#lib/admin/Tiles.svelte';
	import { measured, perSecond, STATES } from '#lib/admin/words.ts';
	import { api, type Schema } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import Lines from '#lib/entity/Lines.svelte';
	import { pageOf } from '#lib/entity/open.ts';
	import Thing from '#lib/entity/Thing.svelte';
	import { explore } from '#lib/explore/choices.ts';
	import ConversationsPanel from '#lib/explore/ConversationsPanel.svelte';
	import Hero from '#lib/explore/Hero.svelte';
	import RankPanel from '#lib/explore/RankPanel.svelte';
	import { scopeOf } from '#lib/explore/subject.ts';
	import TrafficPanel from '#lib/explore/TrafficPanel.svelte';
	import { percent } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import Partial from '#lib/frame/Partial.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import { at, length } from '#lib/time.ts';

	const id = $derived(Number(page.params['id']));
	const body = $derived(focus.ask());
	const router = useGet(
		() => ['router-page', id, body],
		(signal) => api.POST('/routers/{id}/page', { params: { path: { id } }, body, signal })
	);
	const r = $derived(router.data?.router);
	type Event = Schema['RouterEvent'];
	const EVENTS: Record<Event['kind'], string> = {
		'template-changed': 'Changed a template',
		restarted: 'Restarted',
		silent: 'Went silent',
		back: 'Reports again',
		sampled: 'Samples its packets',
		'egress-metering': 'Meters what leaves too',
		clock: 'Its clock is wrong',
		'unknown-interface': 'Named an unknown interface',
		'domain-gone': 'A part of it is gone'
	};
	const cols: Col<Event>[] = [
		{ id: 'at', name: 'When', text: (e) => at(e.at), sort: (e) => e.at },
		{ id: 'kind', name: 'What', text: (e) => EVENTS[e.kind], sort: (e) => EVENTS[e.kind] },
		{ id: 'detail', name: 'Detail', text: (e) => e.detail }
	];
	const tiles = $derived((x: Schema['Router']) => {
		const h = x.health;
		const has = measured(h);
		return [
			{
				name: 'State',
				value: STATES[h.state].name,
				note: h.faults[0] ?? (h.last ? `last packet ${at(h.last)}` : ''),
				tone:
					h.state === 'reporting' && h.faults.length > 0
						? ('attention' as const)
						: STATES[h.state].tone
			},
			{ name: 'Records now', value: has ? perSecond(h.records_per_second) : 'Not known' },
			{
				name: 'Peak, past day',
				value: has ? perSecond(h.peak) : 'Not known',
				note: at(h.peak_at, '')
			},
			{
				name: 'Lost on the way',
				value: has ? percent(h.lost) : 'Not known',
				tone: has && h.lost > 0 ? ('attention' as const) : undefined
			},
			{
				name: 'Clock',
				value: !has
					? 'Not known'
					: Math.abs(h.clock_ms) < 1000
						? 'Right'
						: length(Math.abs(h.clock_ms) / 1000),
				note: has && Math.abs(h.clock_ms) >= 1000 ? (h.clock_ms > 0 ? 'behind' : 'ahead') : ''
			}
		];
	});
</script>

<svelte:head><title>{scopeOf(focus.terms)} · flo</title></svelte:head>
<main>
	<Thing
		kind="Router"
		facts={[
			{ text: r?.site.name ? `at ${r.site.name}` : '', href: r && pageOf(r.site) },
			{ text: r?.address ?? '' }
		]}
		links={[
			...(session.may('admin') ? [{ text: 'Change', href: `/admin/routers/${id}` }] : []),
			{ text: 'Open in Explore', href: explore() }
		]}
	/>
	<Hero />
	<Partial info={router.data?.info} />
	{#if r}<div class="tiles"><Tiles tiles={tiles(r)} /></div>{/if}
	<div class="grid">
		<TrafficPanel span={12} height={320} full={explore('/time')} />
		<Panel title="Its interfaces" span={8} height={280} ask={router}>
			{#snippet children(a)}<Lines rows={a.interfaces} />{/snippet}
		</Panel>
		<Panel title="What it sends to flo" span={4} height={280} ask={router}>
			{#snippet children(a)}<RouterReport report={a.report} />{/snippet}
		</Panel>
		<RankPanel title="Hosts here" field="near.host" name="Host" span={6} height={300} />
		<RankPanel title="Hosts at the other end" field="far.host" name="Host" span={6} height={300} />
		<Panel title="What happened to it" note="In this period" height={120} ask={router}>
			{#snippet children(a)}
				<DataTable
					caption="Events of this router"
					{cols}
					rows={a.events}
					key={(e) => `${e.at} ${e.kind} ${e.detail}`}
					height={320}
					nothing="Nothing that flo noticed."
				/>
			{/snippet}
		</Panel>
		<ConversationsPanel height={480} />
	</div>
</main>

<style>
	.tiles {
		margin-bottom: 16px;
	}
</style>
