<script lang="ts">
	/**
	 * The answer of a matrix in one line: which two share the most, and how much of the traffic that is. Where the limit cut some off
	 * that could share more, it speaks of those shown.
	 */
	import type { Asked } from '#lib/ask/ask.ts';
	import type { Seen } from '#lib/charts/known.ts';
	import { figure, isRate, percent } from '#lib/format.ts';
	import { scopeOf } from '#lib/explore/subject.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import OneWay from './OneWay.svelte';
	import { isOwn, shareOf, type Kind, type Pair } from './matrix.ts';

	interface Props {
		kind: Kind;
		ask: Asked<Seen>;
		pair: Pair | undefined;
		/** No other pair can be larger. */
		sure: boolean;
		/** The pair that has more, and is not one of two of the kind. */
		larger: string;
		/** Only one end is chosen: the pairs are then those of it. */
		one: boolean;
		/** The limit cut some off the matrix. */
		cut: boolean;
	}
	let { kind, ask, pair, sure, larger, one, cut }: Props = $props();
	const answer = $derived(ask.data);
	const share = $derived(answer && pair ? shareOf(pair, answer) : null);
	const complete = $derived(answer?.info.coverage.status === 'complete');
	const none = $derived(answer?.info.coverage.status === 'none');
	/** The matrix keeps every pair, so its answer is not about the pair that is chosen. */
	const about = $derived(focus.terms.filter((t) => one || !isOwn(kind, t)));
</script>

<div class={['said', { old: ask.isPlaceholderData }]}>
	<h1>
		{#if about.length > 0 || !pair}<span class="of">{scopeOf(about)}:</span>{/if}
		{#if ask.error}no answer
		{:else if !answer}&nbsp;
		{:else if pair}
			{!sure ? `Of the ${kind.many} shown, ` : one ? '' : `Between ${kind.many}, `}{pair.near.name} and
			{pair.far.name} share the most{share === null
				? ''
				: `: ${percent(share)} of ${complete ? 'all traffic' : 'what was seen'}`}
		{:else if none}nothing is known of this period
		{:else if one && cut}in no pair of the {kind.many} shown
		{:else}no traffic {complete ? '' : 'seen '}{one
				? `with another ${kind.one}`
				: `between two ${kind.many}`}
		{/if}
	</h1>
	<p class="lead">
		{#if pair && answer}
			{figure(pair, answer.measure)}{isRate(answer.measure) ? ' on average' : ' in all'}, both ways
			together.
		{/if}
		{larger}
		{#if one && cut && !pair}Show more {kind.many} with + at the table.{/if}
		{#if !none}Click a cell to see what the two do with each other.
			<OneWay what="table" />{/if}
	</p>
</div>

<style>
	.said {
		margin-bottom: 16px;
	}
	.old {
		opacity: 0.55;
	}
</style>
