<script lang="ts">
	/** What changed, against the same hours of another day. */
	import { chart, useAnswer } from '../ask/ask.ts';
	import Changed from '../charts/Changed.svelte';
	import { ranked } from '../charts/series.ts';
	import Panel from '../frame/Panel.svelte';
	import { focus } from '../state/focus.svelte.ts';
	import { sameTime } from '../state/terms.ts';
	import { ofRanking } from '../table/numbers.ts';
	import { period } from '../time.ts';
	import { explore, measure } from './choices.ts';
	import { AGAINST, usual } from './compare.ts';
	import { pickOf } from './pick.ts';

	const against = $derived(usual(focus.time));
	const question = $derived(
		chart(
			{
				kind: 'ranking',
				group_by: ['app'],
				limit: 20,
				order: 'change',
				measure: measure(),
				time: against.time,
				compare: { with: against.with }
			},
			'app'
		)
	);
	const changed = useAnswer(() => question);
	/** The same comparison: that page compares the period that it finds in its address. */
	const full = $derived(
		explore('/compare', sameTime(against.time, focus.time) ? {} : { t: against.time.preset ?? '' })
	);
</script>

<Panel
	title="What changed"
	span={3}
	ask={changed}
	{question}
	empty={(a) => a.rows.length === 0}
	table={(a) => ofRanking(a, 'Application')}
	{full}
>
	{#snippet children(a)}
		<p>
			{period(Date.parse(a.info.from), Date.parse(a.info.to), { zone: false })}, {AGAINST[
				a.asked.compare?.with ?? 'previous'
			]}.
		</p>
		<Changed
			rows={ranked(a)}
			measure={a.measure}
			info={a.info}
			before={a.before}
			picked={focus.picked('app')}
			onpick={pickOf('app')}
		/>
		<a href={full}>Compare any two periods</a>
	{/snippet}
</Panel>

<style>
	p {
		margin: 0 0 8px;
		color: var(--ink-secondary);
		font-size: 12.5px;
		line-height: 18px;
	}
	a {
		margin-top: auto;
		padding-top: 10px;
		font-size: 13.5px;
	}
</style>
