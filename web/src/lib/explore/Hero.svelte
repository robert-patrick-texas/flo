<script lang="ts">
	/** The answer that every view of Explore begins with, and who started the traffic. */
	import { chart, useAnswer } from '../ask/ask.ts';
	import { fill, ink, ranked } from '../charts/series.ts';
	import Started from '../charts/Started.svelte';
	import { inAndOut, isRate, percent, whole, words } from '../format.ts';
	import { BETWEEN } from '../frame/states.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { nameOf } from '../state/names.svelte.ts';
	import AddressLine from './AddressLine.svelte';
	import { byApp, measure } from './choices.ts';
	import { headlineOf } from './headline.ts';
	import { narrow } from './pick.ts';
	import { ALL, scopeOf, startsAt, subjectOf } from './subject.ts';
	import { ownsPage } from './ways.ts';

	const apps = useAnswer(byApp);
	const starters = useAnswer(() =>
		chart({ kind: 'ranking', group_by: ['initiator'], measure: measure() }, 'initiator')
	);
	/** While the next answer is on its way the old one stays, and so does what it is about. */
	const terms = $derived(apps.isPlaceholderData ? (apps.data?.asked.selection ?? []) : focus.terms);
	const scope = $derived(scopeOf(terms));
	const subject = $derived(subjectOf(terms));
	/** Whose in and out these are, where the name before the headline does not say it. */
	const owner = $derived(
		apps.data?.asked.view === 'interface'
			? 'This is what the routers saw. It is no total of the enterprise.'
			: scope.startsWith(ALL)
				? BETWEEN
				: ''
	);
	const picked = $derived(focus.picked('app'));
	const first = $derived(apps.data ? headlineOf(apps.data, picked) : null);
	/** What is chosen, by itself: asked only where the answer about all applications does not say it. */
	const only = useAnswer(() =>
		apps.data && !first ? chart({ kind: 'total', measure: measure() }) : null
	);
	const said = $derived(
		first ??
			(apps.data && only.data && !only.isPlaceholderData
				? headlineOf(apps.data, picked, only.data.total)
				: null)
	);
	const names = $derived(
		picked.length > 2
			? `${picked.length} applications`
			: picked.map((id) => nameOf('app', id)).join(' and ')
	);
	const zero = $derived(said?.kind === 'nothing' || said?.kind === 'none');
	const complete = $derived(apps.data?.info.coverage.status === 'complete');
	const none = $derived(apps.data?.info.coverage.status === 'none');
	/** The in and out that the lead writes. */
	const counted = $derived(!none && said && !zero ? apps.data : undefined);
	/** Whether its In is what the address received. What a router saw goes in and out of its interfaces. */
	const owns = $derived(
		counted?.total.in !== undefined &&
			counted.asked.view !== 'interface' &&
			subject.kind === 'address' &&
			ownsPage(terms, subject.address)
	);
	const where = $derived(startsAt(starters.data?.asked.selection ?? focus.terms));
</script>

<div class="hero">
	<div class={{ old: apps.isPlaceholderData }}>
		<h1>
			<span class="of">{scope}:</span>
			{#if apps.error ?? only.error}no answer
			{:else if said?.kind === 'lead'}
				{const { name, slot, share, chosen } = $derived(said.lead)}
				{#snippet word()}<mark style:--c={fill(slot)} style:--on={ink(slot)}>
						{name || names}
					</mark>{/snippet}
				{#if chosen}{@render word()}
					{`${picked.length > 1 ? 'are' : 'is'} ${percent(share)} of traffic`}
				{:else}{percent(share)} of traffic is {@render word()}{/if}
			{:else if said?.kind === 'nothing'}{complete ? 'no traffic' : 'no traffic seen'}
			{:else if said?.kind === 'none'}no traffic{complete ? '' : ' seen'} of {names}
			{:else if said?.kind === 'unknown'}{none
					? 'nothing is known of this period'
					: 'not all of it is known'}
			{/if}
		</h1>
		<p class="lead">
			{#if counted}
				{const own = $derived(said?.kind === 'lead' && said.lead.chosen ? said.lead : null)}
				{inAndOut(own ?? counted.total, counted.measure)}{isRate(counted.measure)
					? ' on average'
					: ' in all'}{own ? `, of ${words(whole(counted.total), counted.measure)}` : ''}.
				<span class={{ wide: owner === BETWEEN }}>{owner}</span>
			{:else if zero && !complete}
				A part of the period is not covered, so there can be more.
			{/if}
			{#if subject.kind === 'address'}
				<AddressLine address={subject.address} {owns} />
			{:else if apps.data && !none}<span class="wide">Click anything in a chart to narrow it.</span>
			{/if}
		</p>
	</div>
	{#if starters.data && starters.data.rows.length > 0}
		<div class={{ old: starters.isPlaceholderData }}>
			<Started
				rows={ranked(starters.data).map((r) => ({ id: r.id, in: r.in, out: r.out }))}
				measure={starters.data.measure}
				{where}
				picked={focus.picked('initiator')}
				onpick={(id) => narrow([{ field: 'initiator', id }])}
			/>
		</div>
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
	/* The first chart has to stand on the first screen. The menu of each chart explains where traffic between two sites stands. */
	@media (max-width: 760px) {
		.wide {
			display: none;
		}
	}
</style>
