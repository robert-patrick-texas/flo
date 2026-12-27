<script lang="ts">
	/** Network today: a few things, large. What most of the traffic is, how much there is now, what changed, and what needs a look. */
	import { chart, moves, useAnswer } from '../ask/ask.ts';
	import FlowChart from '../charts/FlowChart.svelte';
	import { fill, ink, seriesOf } from '../charts/series.ts';
	import { headlineOf } from '../explore/headline.ts';
	import { percent, words } from '../format.ts';
	import Said from '../frame/Said.svelte';
	import { gapWords, hasFlows, nothing, troubleOf } from '../frame/states.ts';
	import Waiting from '../frame/Waiting.svelte';
	import { focus } from '../state/focus.svelte.ts';
	import { clock } from '../time.ts';
	import Changes from './Changes.svelte';
	import { upright, type Size } from './layout.ts';
	import Look from './Look.svelte';

	let { room, now }: { room: Size; now: number } = $props();
	const apps = useAnswer(() => chart({ kind: 'series', group_by: ['app'], limit: 8 }));
	const tall = $derived(upright(room));
	let high = $state(0);

	const direction = $derived(focus.view.direction);
	const traffic = $derived(
		direction === 'in' ? 'inbound traffic' : direction === 'out' ? 'outbound traffic' : 'traffic'
	);
	const said = $derived(apps.data ? headlineOf(apps.data, []) : null);
	const series = $derived(apps.data ? seriesOf(apps.data) : null);
	const info = $derived(apps.data?.info);
	/** Nothing at all is known: no headline about a part of it, and no chart with a scale. */
	const none = $derived(info?.coverage.status === 'none');
	/** Two exact times can end long ago, and their last point is not now. */
	const when = $derived(
		!series || (apps.data && moves([apps.data.asked]))
			? 'now'
			: `at ${clock(series.time(series.n - 1))}`
	);
	const newest = $derived(
		(series?.dirs ?? []).map((d) => ({
			d,
			says: `${d === 'in' ? '↑ In' : '↓ Out'} ${when}`,
			value: words(series?.total[d][series.n - 1]).split(' ')
		}))
	);
</script>

<div class={['today', { tall }]}>
	<div class="answer">
		<h2>
			{#if said?.kind === 'lead'}
				{percent(said.lead.share)} of {traffic} is
				<mark style:--c={fill(said.lead.slot)} style:--on={ink(said.lead.slot)}>
					{said.lead.name}
				</mark>
			{:else if said?.kind === 'nothing'}
				{info?.coverage.status === 'complete' ? 'No traffic' : 'No traffic seen'}
			{:else if info && none}
				{hasFlows(info.newest) ? 'No data in this period' : 'No flow has arrived yet'}
			{:else if said}Not all of the traffic is known
			{:else}Network today{/if}
		</h2>
		<dl>
			{#each newest as n (n.d)}
				<div>
					<dt>{n.says}</dt>
					{#if n.value[0] === 'no'}<dd class="none">no data</dd>
					{:else}<dd>{n.value[0]}<small>{n.value[1]}</small></dd>{/if}
				</div>
			{/each}
		</dl>
	</div>
	<section class="chart" aria-label="Traffic by application" bind:clientHeight={high}>
		{#if apps.error}<Said trouble={troubleOf(apps.error)} height={high} />
		{:else if !series}<Waiting height={high} />
		{:else if none}<Said nothing={nothing([], info)} height={high} />
		{:else if high > 0}
			<FlowChart
				{series}
				mode={direction}
				height={high}
				size={1.08}
				most={34}
				live
				gap={gapWords(info)}
				label="Traffic by application"
			/>
		{/if}
	</section>
	<div class="side">
		<section aria-label="What needs a look"><Look {now} /></section>
		<section aria-label="What changed most"><Changes /></section>
	</div>
</div>

<style>
	.today {
		display: grid;
		grid-template: auto minmax(0, 1fr) / minmax(0, 1fr) 336px;
		gap: 14px 32px;
		height: 100%;
	}
	.answer {
		grid-column: 1 / -1;
		display: flex;
		flex-wrap: wrap;
		align-items: end;
		justify-content: space-between;
		gap: 8px 40px;
	}
	h2 {
		margin: 0;
		font: 700 52px/62px var(--font-body);
		letter-spacing: -0.03em;
		text-wrap: balance;
	}
	mark {
		padding: 0 0.22em 0.02em;
		border-radius: var(--corner);
		background: var(--c);
		color: var(--on);
		-webkit-box-decoration-break: clone;
		box-decoration-break: clone;
	}
	dl {
		display: flex;
		gap: 32px;
		margin: 0;
	}
	dt {
		color: var(--ink-secondary);
	}
	dd {
		margin: 0;
		font-size: 36px;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
		letter-spacing: -0.02em;
		line-height: 40px;
	}
	dd small {
		margin-left: 5px;
		color: var(--ink-muted);
		font-weight: 400;
		font-size: 17px;
		letter-spacing: 0;
	}
	.none {
		color: var(--ink-muted);
		font-size: 24px;
		font-weight: 400;
	}
	.chart {
		min-width: 0;
		min-height: 0;
		overflow: hidden;
	}
	/* A list that has no room below the other one goes to a column out of sight: a title without its rows says nothing. */
	.side {
		display: flex;
		flex-flow: column wrap;
		gap: 22px;
		min-height: 0;
		overflow: hidden;
	}
	.side section {
		width: 100%;
	}
	/* What the two lists have in common. */
	.side :global(h3) {
		margin: 0 0 4px;
		color: var(--ink-secondary);
		font: 600 14px/20px var(--font-body);
		letter-spacing: 0;
	}
	.side :global(p) {
		margin: 0;
		color: var(--ink-secondary);
	}
	.side :global(.doubt) {
		color: var(--ink-warning);
		font-size: 12.5px;
		line-height: 17px;
	}
	/* An upright screen has the chart in the middle, and the two lists side by side below it. */
	.tall {
		grid-template: auto minmax(0, 1fr) auto / minmax(0, 1fr);
	}
	.tall h2 {
		font-size: 44px;
		line-height: 54px;
	}
	.tall .side {
		flex-flow: row wrap;
		gap: 16px 24px;
	}
	.tall .side section {
		width: auto;
		flex: 1 1 260px;
	}
</style>
