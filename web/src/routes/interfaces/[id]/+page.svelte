<script lang="ts">
	/** One interface: what filled this circuit, and how far the flows explain what it counted (R-19). */
	import { page } from '$app/state';
	import LineChart from '#lib/admin/LineChart.svelte';
	import { api, type Schema } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import { ofFive, ofLines } from '#lib/entity/five.ts';
	import Fives from '#lib/entity/Fives.svelte';
	import { pageOf } from '#lib/entity/open.ts';
	import Thing from '#lib/entity/Thing.svelte';
	import { explore } from '#lib/explore/choices.ts';
	import ConversationsPanel from '#lib/explore/ConversationsPanel.svelte';
	import Hero from '#lib/explore/Hero.svelte';
	import { ROLES } from '#lib/explore/line.ts';
	import RankPanel from '#lib/explore/RankPanel.svelte';
	import { scopeOf } from '#lib/explore/subject.ts';
	import TrafficPanel from '#lib/explore/TrafficPanel.svelte';
	import { words } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import Partial from '#lib/frame/Partial.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';

	const id = $derived(Number(page.params['id']));
	/** All of the interface, whatever else is chosen: its counters know no application. */
	const body = $derived({ time: focus.time });
	const line = useGet(
		() => ['interface-page', id, body],
		(signal) => api.POST('/interfaces/{id}/page', { params: { path: { id } }, body, signal })
	);
	const x = $derived(line.data?.interface);
	const circuit = $derived(line.data?.circuit);
	const chosen = $derived(focus.terms.length > 1);
	type Page = Schema['InterfacePage'];
	const lines = (a: Page, way: 'in' | 'out') => [
		...(a.from_counters
			? [{ name: 'counted', values: way === 'in' ? a.counter_in : a.counter_out }]
			: []),
		{
			name: 'by flows',
			values: way === 'in' ? a.flow_in : a.flow_out,
			...(a.from_counters ? { thin: true } : {})
		}
	];
</script>

<svelte:head><title>{scopeOf(focus.terms)} · flo</title></svelte:head>
<main>
	<Thing
		kind="Interface"
		facts={[
			{ text: x ? `of ${x.router.name}` : '', href: x && pageOf(x.router) },
			{ text: x?.site.name ? `at ${x.site.name}` : '', href: x && pageOf(x.site) },
			{ text: x?.description ?? '' },
			{ text: x ? (x.role === 'not-set' ? 'role not set' : ROLES[x.role]) : '' },
			{
				text: circuit
					? `${circuit.name}${circuit.carrier ? `, ${circuit.carrier}` : ''}${circuit.backup ? ', backup' : ''}`
					: x
						? 'no circuit'
						: ''
			}
		]}
		links={[
			{ text: 'How full it was', href: explore('/line') },
			{ text: 'Open in Explore', href: explore() }
		]}
	/>
	<Hero />
	<Partial info={line.data?.info} />
	<div class="grid">
		<Panel
			title="Five figures"
			note={chosen ? 'All of the interface, and not only what is chosen' : undefined}
			span={7}
			height={300}
			ask={line}
			table={ofFive}
		>
			{#snippet children(a)}<Fives page={a} />{/snippet}
		</Panel>
		<Panel
			title={line.data?.from_counters === false ? 'What the flows say' : 'Counters and flows'}
			note={line.data?.from_counters === false ? '' : 'They should lie on each other'}
			span={5}
			height={300}
			ask={line}
			table={ofLines}
		>
			{#snippet children(a)}
				{#each ['in', 'out'] as const as way (way)}
					<LineChart
						label={way === 'in' ? '↑ In' : '↓ Out'}
						start={Date.parse(a.start)}
						step={a.step}
						lines={lines(a, way)}
						say={(v) => words(v)}
						height={135}
					/>
				{/each}
				<p>
					{a.from_counters
						? 'The area is what the interface counted, and the line what the flows hold.'
						: 'What the flows hold.'} Each packet of the flows has {words(18, 'bytes')} more here: its
					framing.
				</p>
			{/snippet}
		</Panel>
		<TrafficPanel span={12} height={340} full={explore('/time')} />
		<RankPanel title="Hosts here" field="near.host" name="Host" span={4} height={320} />
		<RankPanel title="Hosts at the other end" field="far.host" name="Host" span={4} height={320} />
		<RankPanel title="By service" field="service" name="Service" span={4} height={320} />
		<ConversationsPanel height={480} />
	</div>
</main>

<style>
	p {
		margin: 8px 0 0;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
</style>
