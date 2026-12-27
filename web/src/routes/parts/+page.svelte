<script lang="ts">
	/**
	 * Every shared part on one page, fed by the API: for the browser tests, and for whoever builds a page and wants to see how
	 * a part is used. No page leads here.
	 */
	import { MediaQuery } from 'svelte/reactivity';
	import { chart, useAnswer } from '#lib/ask/ask.ts';
	import Changed from '#lib/charts/Changed.svelte';
	import FlowChart from '#lib/charts/FlowChart.svelte';
	import RankBars from '#lib/charts/RankBars.svelte';
	import Readout from '#lib/charts/Readout.svelte';
	import { fill, ink, ranked, restWords, seriesOf } from '#lib/charts/series.ts';
	import Started from '#lib/charts/Started.svelte';
	import { inAndOut, percent, whole } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import Partial from '#lib/frame/Partial.svelte';
	import { gapWords } from '#lib/frame/states.ts';
	import { linkOf } from '#lib/links.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { ofRanking, ofSeries } from '#lib/table/numbers.ts';
	import More from './More.svelte';

	/** A finger reads the time chart, and does not zoom it. */
	const finger = new MediaQuery('(pointer: coarse)');
	let at = $state<number | null>(null);
	let over = $state<string | null>(null);
	let wide = $state(1440);
	let sites = $state(18);
	const phone = $derived(wide < 760);
	const split = $derived(focus.option('split') === '1');
	const mode = $derived(focus.view.direction);

	const appsAsked = $derived(chart({ kind: 'series', group_by: ['app'], limit: 20 }, 'app'));
	const apps = useAnswer(() => appsAsked);
	const changedAsked = $derived(
		chart(
			{
				kind: 'ranking',
				group_by: ['app'],
				limit: 20,
				order: 'change',
				compare: { with: 'day-before' }
			},
			'app'
		)
	);
	const changed = useAnswer(() => changedAsked);
	const sitesAsked = $derived(
		chart({ kind: 'ranking', group_by: ['near.site'], limit: sites, trend: true }, 'near.site')
	);
	const busiest = useAnswer(() => sitesAsked);
	const starters = useAnswer(() =>
		chart({ kind: 'ranking', group_by: ['initiator'] }, 'initiator')
	);

	const pick = (field: string) => (id: string, name: string, add: boolean) =>
		focus.toggle(field, id, name, add);
	/** The largest application, or the chosen one. A share needs both numbers: without one of them nothing is said. */
	const lead = $derived.by(() => {
		if (!apps.data) return null;
		const rows = ranked(apps.data)
			.map((r) => ({ ...r, value: whole(r) ?? 0 }))
			.sort((a, b) => b.value - a.value);
		const chosen = focus.picked('app');
		const row = rows.find((r) => chosen.includes(r.id)) ?? rows[0];
		const total = whole(apps.data.total) ?? 0;
		return row && row.value > 0 && total > 0 ? { ...row, share: row.value / total } : null;
	});
</script>

<svelte:window bind:innerWidth={wide} />
<svelte:head><title>Parts · flo</title></svelte:head>
<main>
	<div class="hero">
		<div>
			<h1>
				<span class="of">All parts:</span>
				{#if lead}{percent(lead.share)} of traffic is
					<mark style:--c={fill(lead.slot ?? 9)} style:--on={ink(lead.slot ?? 9)}>
						{lead.name}
					</mark>{/if}
			</h1>
			{#if apps.data}
				<p class="lead">
					{inAndOut(apps.data.total)} on average.
				</p>
			{/if}
		</div>
		{#if starters.data}
			<Started
				rows={ranked(starters.data).map((r) => ({ id: r.id, in: r.in, out: r.out }))}
				picked={focus.picked('initiator')}
				onpick={(id) => focus.toggle('initiator', id)}
			/>
		{/if}
	</div>
	<Partial info={apps.data?.info} />
	<div class="grid">
		<Panel
			title="Traffic by application"
			hint={finger.current ? 'Touch it to read a moment' : 'Drag across to zoom in'}
			span={9}
			height={460}
			ask={apps}
			question={appsAsked}
			empty={(a) => a.rows.length === 0}
			table={(a) => ofSeries(seriesOf(a))}
			full="/parts"
		>
			{#snippet tools()}
				<span class="seg small" role="group" aria-label="How to draw it">
					<button aria-pressed={!split} onclick={() => focus.setOption('split', null)}>
						Mirrored
					</button>
					<button aria-pressed={split} onclick={() => focus.setOption('split', '1')}>
						Two charts
					</button>
				</span>
			{/snippet}
			{#snippet children(a)}
				{const series = $derived(seriesOf(a))}
				<Readout {series} {at} {mode} bind:over picked={focus.picked('app')} onpick={pick('app')} />
				<FlowChart
					{series}
					{mode}
					{split}
					bind:at
					bind:over
					label="Traffic by application"
					height={phone ? 300 : 392}
					gap={gapWords(a.info)}
					picked={focus.picked('app')}
					onpick={pick('app')}
					onrange={(from, to) => focus.zoom({ from, to })}
				/>
			{/snippet}
		</Panel>
		<Panel
			title="What changed"
			span={3}
			height={400}
			ask={changed}
			question={changedAsked}
			empty={(a) => a.rows.length === 0}
			table={(a) => ofRanking(a, 'Application')}
		>
			{#snippet children(a)}
				<Changed
					rows={ranked(a)}
					info={a.info}
					before={a.before}
					picked={focus.picked('app')}
					onpick={pick('app')}
				/>
			{/snippet}
		</Panel>
		<Panel
			title="Busiest sites"
			span={5}
			height={500}
			ask={busiest}
			question={sitesAsked}
			empty={(a) => a.rows.length === 0}
			steps={[5, 10, 18, 30, 50]}
			bind:step={sites}
			table={(a) => ofRanking(a, 'Site')}
		>
			{#snippet children(a)}
				<RankBars
					rows={ranked(a)}
					rest={restWords(a)}
					picked={focus.picked('site')}
					onpick={pick('site')}
					href={(id) => linkOf('site', id)}
				/>
			{/snippet}
		</Panel>
		<Panel title="For a wall" ask={apps} table={(a) => ofSeries(seriesOf(a))}>
			{#snippet children(a)}
				<FlowChart
					series={seriesOf(a)}
					label="Traffic by application, for a wall"
					height={phone ? 300 : 460}
					size={phone ? 1 : 1.7}
					most={30}
					live
				/>
			{/snippet}
		</Panel>
		<More sites={busiest.data} {phone} />
	</div>
</main>
