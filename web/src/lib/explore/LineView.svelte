<script lang="ts">
	/** An interface or a circuit against its rate: how full it was, what filled it, and who. */
	import { chart, useAnswer } from '../ask/ask.ts';
	import Readout from '../charts/Readout.svelte';
	import { seriesOf } from '../charts/series.ts';
	import { words } from '../format.ts';
	import Panel from '../frame/Panel.svelte';
	import { gapWords } from '../frame/states.ts';
	import { pageOf } from '../entity/open.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { isChosen, partOf } from '../state/terms.ts';
	import { ofSeries } from '../table/numbers.ts';
	import { points } from '../time.ts';
	import ChartPanel from './ChartPanel.svelte';
	import ConversationsPanel from './ConversationsPanel.svelte';
	import { ROLES, useLine } from './line.ts';
	import { together } from './pages.svelte.ts';
	import { pickOf } from './pick.ts';
	import RankPanel from './RankPanel.svelte';
	import RateChart from './RateChart.svelte';
	import { phone } from './screen.ts';
	import TrafficPanel from './TrafficPanel.svelte';
	import { overWords, stepFor, useOf } from './use.ts';
	import UseBars from './UseBars.svelte';

	let { kind, id }: { kind: 'interface' | 'circuit'; id: string } = $props();
	const line = useLine(
		() => kind,
		() => id
	);
	/** Both ways, whatever the page shows: a line can be full in one of them alone. Always as a rate. */
	const question = $derived(
		chart(
			{
				kind: 'series',
				group_by: ['app'],
				limit: 20,
				direction: 'both',
				measure: 'bits_per_second'
			},
			'app'
		)
	);
	const apps = useAnswer(() => question);
	const shown = $derived(apps.data ? partOf(apps.data.info) : null);
	/** All of the line, whatever else is chosen: a part of it would make a full line look empty. */
	const means = useAnswer(() =>
		shown
			? {
					...chart({
						kind: 'series',
						direction: 'both',
						measure: 'bits_per_second',
						step: stepFor(shown.to - shown.from)
					}),
					selection: focus.terms.filter((t) => t.field === kind)
				}
			: null
	);
	/** The chart keeps all applications after a click on one. Any other choice leaves a part of the line. */
	const part = $derived(focus.terms.some((t) => t.field !== kind && !isChosen(t, 'app')));
	let at = $state<number | null>(null);
	const rate = $derived(line.data?.rate ?? null);
	const bare = $derived(line.data !== undefined && !rate);
	const what = $derived(line.data?.of === 'circuit' ? 'the circuit' : 'the port');
	const ask = together(apps, line);
	const usage = together(means, line);
</script>

<div class="grid">
	{#if bare}
		<TrafficPanel span={12} />
	{:else}
		<ChartPanel
			title="Against its rate"
			note={part
				? 'Only what is chosen, against the whole rate'
				: 'Each way has the whole rate for itself'}
			span={9}
			height={phone.current ? 440 : 540}
			{ask}
			{question}
			empty={(a) => a.rows.length === 0}
			table={(a) => ofSeries(seriesOf(a))}
		>
			{#snippet children(a)}
				{const series = $derived(seriesOf(a))}
				<Readout {series} {at} picked={focus.picked('app')} onpick={pickOf('app')} />
				{#if rate}
					<RateChart
						{series}
						{rate}
						bind:at
						label="Traffic against the rate of {what}"
						height={phone.current ? 360 : 470}
						gap={gapWords(a.info)}
						picked={focus.picked('app')}
					/>
				{/if}
			{/snippet}
		</ChartPanel>
	{/if}
	<div class="stack" style:--span={bare ? 12 : 3}>
		<Panel title="How full it was" height={150} ask={usage}>
			{#snippet children(a)}
				{const total = $derived(seriesOf(a).total)}
				{const step = $derived(a.info.step ?? 60)}
				{const up = $derived(useOf(total.in, step, rate?.in ?? null))}
				{const down = $derived(useOf(total.out, step, rate?.out ?? null))}
				<UseBars {up} {down} {rate} />
				<p>
					{#if overWords(up, down)}<b>{overWords(up, down)}.</b>{/if}
					{#if part}This is all of the line, and not only what is chosen.{/if}
					The bar is the 95th percentile of {points(step).replace(' points', '')} means. These are the
					packets alone: a counter of the line shows a little more, because it includes framing.
				</p>
			{/snippet}
		</Panel>
		<Panel title="What it is" height={150} ask={line}>
			{#snippet children(l)}
				<dl>
					{#if l.router}<dt>Router</dt>
						<dd><a href={pageOf(l.router)}>{l.router.name}</a></dd>{/if}
					{#if l.site?.name}<dt>Site</dt>
						<dd><a href={pageOf(l.site)}>{l.site.name}</a></dd>{/if}
					{#if l.interface}
						<dt>Interface</dt>
						<dd>
							{l.interface.name}{l.interface.description ? `, ${l.interface.description}` : ''}
						</dd>
						<dt>Role</dt>
						<dd>{ROLES[l.interface.role]}</dd>
						<dt>Port speed</dt>
						<dd>{l.interface.speed ? words(l.interface.speed) : 'not known'}</dd>
					{/if}
					<dt>Circuit</dt>
					<dd>
						{#if l.circuit}{l.circuit.name}, {l.circuit.carrier || 'carrier not known'}{l.circuit
								.backup
								? ', backup'
								: ''}{:else if l.rate}None. The speed of the port stands for it.{:else}None. Nobody
							has said how fast this line is, so there are no percentages.{/if}
					</dd>
				</dl>
			{/snippet}
		</Panel>
	</div>
	<RankPanel title="Hosts here" field="near.host" name="Host" of="bits_per_second" />
	<RankPanel title="Hosts at the other end" field="far.host" name="Host" of="bits_per_second" />
	<RankPanel
		title="Marking"
		note="DSCP of the packets"
		field="dscp"
		name="DSCP"
		of="bits_per_second"
	/>
	<ConversationsPanel limit={20} height={420} />
</div>

<style>
	p {
		margin: 10px 0 0;
		color: var(--ink-muted);
		font-size: 12.5px;
		line-height: 17px;
	}
	dl {
		display: grid;
		grid-template-columns: 84px minmax(0, 1fr);
		gap: 5px 10px;
		margin: 0;
		font-size: 13.5px;
	}
	dt {
		color: var(--ink-muted);
	}
	dd {
		margin: 0;
		overflow-wrap: anywhere;
	}
</style>
