<script lang="ts">
	/** Any two periods: their totals, their shape, and what changed most by amount and by percent. */
	import { chart, useAnswer, type Answer } from '../ask/ask.ts';
	import Changed from '../charts/Changed.svelte';
	import { ranked, seriesOf } from '../charts/series.ts';
	import { covered, inAndOut, signed } from '../format.ts';
	import Panel from '../frame/Panel.svelte';
	import { unsure } from '../frame/states.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { exact, partOf, sameTime } from '../state/terms.ts';
	import { ofRanking } from '../table/numbers.ts';
	import { fromInput, period, toInput } from '../time.ts';
	import { changeBetween, shareWords } from './change.ts';
	import ChangeTable from './ChangeTable.svelte';
	import Choice from './Choice.svelte';
	import { measure } from './choices.ts';
	import { compareOf, LEAST, readStart, wayFor, WAYS, writeStart } from './compare.ts';
	import { FIELDS, oneOf, worded } from './fields.ts';
	import { watch } from './pages.svelte.ts';
	import { pickOf } from './pick.ts';
	import { phone } from './screen.ts';
	import TwoPeriods from './TwoPeriods.svelte';

	const by = $derived(oneOf(FIELDS, focus.option('by'), 'app'));
	const way = $derived(oneOf(WAYS, focus.option('with'), wayFor(focus.time)).id);
	const least = $derived(oneOf(LEAST, focus.option('least'), '1000000').id);

	const shape = $derived(chart({ kind: 'series', measure: measure() }));
	const now = useAnswer(() => shape);
	/** A period that follows the clock has its times only in an answer. */
	const first = $derived(
		now.data && sameTime(now.data.asked.time, focus.time)
			? partOf(now.data.info)
			: partOf(focus.time)
	);
	const start = $derived(
		readStart(focus.option('start')) ?? (first ? 2 * first.from - first.to : null)
	);
	const compare = $derived(compareOf(way, start, first));
	const ranking = $derived(
		compare
			? chart(
					{
						kind: 'ranking',
						group_by: [by.id],
						limit: 12,
						order: 'change',
						measure: measure(),
						compare
					},
					by.id
				)
			: null
	);
	const amounts = useAnswer(() => ranking);
	const relative = $derived(
		ranking
			? { ...ranking, limit: 30, order: 'change_percent' as const, minimum: Number(least) }
			: null
	);
	const percents = useAnswer(() => relative);
	/** Its times come from the comparison, so that the line is about the very hours of the figures. */
	const was = useAnswer(() => {
		const other = amounts.data?.before && partOf(amounts.data.before);
		const step = now.data?.info.step;
		return other ? { ...shape, time: exact(other), ...(step ? { step } : {}) } : null;
	});
	watch(was);
	const times = (i: { from: string; to: string }): string =>
		period(Date.parse(i.from), Date.parse(i.to));
	/** Each way by itself: a rise of one can hide a fall of the other. */
	const changes = (a: Answer): { way: string; amount: string; share: string }[] =>
		(['in', 'out'] as const).flatMap((d) => {
			if (a.total[d] === undefined) return [];
			const c = changeBetween(a.total[d], d === 'in' ? a.total.before_in : a.total.before_out);
			const amount = c.by === null ? 'Not known' : signed(c.by, a.measure);
			return [{ way: d, amount, share: c.by === null ? '' : `${shareWords(c)} ` }];
		});
	const fresh = $derived(was.data && !was.isPlaceholderData ? was.data : null);
</script>

<div class="grid">
	<Panel
		title="Two periods"
		height={400}
		ask={amounts}
		{...ranking ? { question: ranking } : {}}
		empty={() => false}
	>
		{#snippet tools()}
			<Choice
				label="Against"
				options={WAYS}
				value={way}
				onchoose={(w) => focus.setOption('with', w)}
			/>
		{/snippet}
		{#snippet children(a)}
			<div class="two">
				<div>
					<h3>This period</h3>
					<p>{times(a.info)}</p>
					<b>{inAndOut(a.total, a.measure)}</b>
					<p>{covered(a.info.coverage)}</p>
				</div>
				<div>
					<h3>The other one</h3>
					{#if way === 'period' && start !== null}
						<label>
							Begins
							<input
								type="datetime-local"
								value={toInput(start)}
								onchange={(e) => {
									const at = fromInput(e.currentTarget.value);
									if (at !== null) focus.setOption('start', writeStart(at));
								}}
							/>
						</label>
					{/if}
					<p>{a.before ? times(a.before) : 'No other period'}</p>
					<b>
						{inAndOut(
							{
								in: a.total.in === undefined ? undefined : a.total.before_in,
								out: a.total.out === undefined ? undefined : a.total.before_out
							},
							a.measure
						)}
					</b>
					<p>{covered(a.before?.coverage)}</p>
				</div>
				<div>
					<h3>Change</h3>
					{#each changes(a) as c (c.way)}
						<b>{c.amount}<small>{c.share}{c.way}</small></b>
					{/each}
					{#if unsure(a.info, a.before)}
						<p class="unsure">▲ Not sure: {unsure(a.info, a.before)}</p>
					{/if}
				</div>
			</div>
			{#if now.data}
				<TwoPeriods
					now={seriesOf(now.data)}
					before={fresh ? seriesOf(fresh) : null}
					mode={focus.view.direction}
					height={phone.current ? 240 : 300}
				/>
			{/if}
		{/snippet}
	</Panel>
	<Panel
		title="Changed most, by amount"
		span={6}
		height={420}
		ask={amounts}
		{...ranking ? { question: ranking } : {}}
		empty={(a) => a.rows.length === 0}
		table={(a) => ofRanking(worded(a), by.name)}
	>
		{#snippet tools()}
			<Choice
				label="By"
				options={FIELDS}
				value={by.id}
				onchoose={(f) => focus.setOption('by', f === 'app' ? null : f)}
			/>
		{/snippet}
		{#snippet children(a)}
			<Changed
				rows={ranked(worded(a))}
				measure={a.measure}
				info={a.info}
				before={a.before}
				most={12}
				picked={focus.picked(by.id)}
				onpick={pickOf(by.id)}
			/>
		{/snippet}
	</Panel>
	<Panel
		title="Changed most, by percent"
		span={6}
		height={420}
		ask={percents}
		{...relative ? { question: relative } : {}}
		empty={(a) => a.rows.length === 0}
	>
		{#snippet tools()}
			<Choice
				label="Leave out"
				options={LEAST}
				value={least}
				onchoose={(l) => focus.setOption('least', l === '1000000' ? null : l)}
			/>
		{/snippet}
		{#snippet children(a)}
			<ChangeTable
				rows={ranked(worded(a))}
				measure={a.measure}
				name={by.name}
				doubt={unsure(a.info, a.before)}
				picked={focus.picked(by.id)}
				onpick={pickOf(by.id)}
			/>
		{/snippet}
	</Panel>
</div>

<style>
	.two {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: 8px 32px;
		margin-bottom: 14px;
	}
	h3 {
		margin: 0;
		color: var(--ink-secondary);
		font: 600 13px/20px var(--font-body);
	}
	p {
		margin: 0;
		color: var(--ink-secondary);
		font-size: 13px;
	}
	b {
		display: block;
		font-size: 17px;
		line-height: 26px;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
	}
	small {
		margin-left: 8px;
		color: var(--ink-secondary);
		font-size: 13px;
		font-weight: 400;
	}
	.unsure {
		color: var(--ink-warning);
	}
	label {
		display: flex;
		align-items: center;
		gap: 8px;
		font-size: 13px;
	}
	input {
		height: max(30px, var(--touch));
		min-width: 0;
		padding: 0 8px;
		border: 1px solid var(--edge-control);
		border-radius: 5px;
		background: var(--surface);
		color: var(--ink);
		font-size: 13px;
	}
	@media (max-width: 760px) {
		.two {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
