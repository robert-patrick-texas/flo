<script lang="ts">
	/** The answer that every view of Explore begins with, and who started the traffic. */
	import { chart, useAnswer } from '../ask/ask.ts';
	import { fill, ink, ranked } from '../charts/series.ts';
	import Started from '../charts/Started.svelte';
	import { inAndOut, isRate, percent } from '../format.ts';
	import { focus } from '../state/focus.svelte.ts';
	import AddressLine from './AddressLine.svelte';
	import { byApp, measure } from './choices.ts';
	import { headlineOf } from './headline.ts';
	import { narrow } from './pick.ts';
	import { scopeOf, subjectOf } from './subject.ts';

	const apps = useAnswer(byApp);
	const starters = useAnswer(() =>
		chart({ kind: 'ranking', group_by: ['initiator'], measure: measure() }, 'initiator')
	);
	const scope = $derived(scopeOf(focus.terms));
	const subject = $derived(subjectOf(focus.terms));
	const said = $derived(apps.data ? headlineOf(apps.data, focus.picked('app')) : null);
	const complete = $derived(apps.data?.info.coverage.status === 'complete');
	/** Where the near end is no place, "at the site" would say something that nobody knows. */
	const where = $derived(
		focus.empty || focus.terms.some((t) => /^(near\.)?(site|region|site_kind)$/.test(t.field))
			? 'at the site'
			: 'here'
	);
</script>

<div class="hero">
	<div class={{ old: apps.isPlaceholderData }}>
		<h1>
			<span class="of">{scope}:</span>
			{#if apps.error}no answer
			{:else if said?.kind === 'lead'}
				{const { name, slot, share, chosen } = $derived(said.lead)}
				{#snippet word()}<mark style:--c={fill(slot)} style:--on={ink(slot)}>{name}</mark>{/snippet}
				{#if chosen}{@render word()} is {percent(share)} of traffic{:else}{percent(share)} of traffic
					is
					{@render word()}{/if}
			{:else if said?.kind === 'nothing'}{complete ? 'no traffic' : 'no traffic seen'}
			{:else if said?.kind === 'unknown'}not all of it is known
			{/if}
		</h1>
		<p class="lead">
			{#if apps.data && said?.kind !== 'nothing'}
				{inAndOut(apps.data.total, apps.data.measure)}{isRate(apps.data.measure)
					? ' on average'
					: ' in all'}.
			{:else if said?.kind === 'nothing' && !complete}
				A part of the period is not covered, so there can be more.
			{/if}
			{#if subject.kind === 'address'}
				<AddressLine address={subject.address} />
			{:else if apps.data}Click anything in a chart to narrow it.{/if}
		</p>
	</div>
	{#if starters.data && starters.data.rows.length > 0}
		<Started
			rows={ranked(starters.data).map((r) => ({ id: r.id, in: r.in, out: r.out }))}
			measure={starters.data.measure}
			{where}
			picked={focus.picked('initiator')}
			onpick={(id) => narrow([{ field: 'initiator', id }])}
		/>
	{/if}
</div>

<style>
	/* The chart below stays where it is while the answer changes: there is room for the lines from the start. */
	.hero {
		min-height: 88px;
	}
	.lead {
		min-height: 21px;
	}
	.old {
		opacity: 0.6;
		transition: opacity 160ms var(--ease);
	}
	@media (max-width: 760px) {
		.lead {
			min-height: 42px;
		}
	}
</style>
