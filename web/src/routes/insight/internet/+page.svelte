<script lang="ts">
	/** Internet and cloud: how much depends on each provider, where it leaves, and what both sides of the firewall saw. */
	import { useAnswer } from '#lib/ask/ask.ts';
	import { byApp } from '#lib/explore/choices.ts';
	import { together, watch } from '#lib/explore/pages.svelte.ts';
	import { scopeOf } from '#lib/explore/subject.ts';
	import WaysPanel from '#lib/explore/WaysPanel.svelte';
	import { inAndOut, percent, whole } from '#lib/format.ts';
	import Partial from '#lib/frame/Partial.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { hasSize } from '#lib/state/terms.ts';
	import Exits from './Exits.svelte';
	import { largest, online, partOfAll, PROVIDER, withPartners } from './internet.ts';
	import Lines from './Lines.svelte';
	import OverTime from './OverTime.svelte';
	import Rank from './Rank.svelte';
	import Servers from './Servers.svelte';
	import Shares from './Shares.svelte';
	import Sides from './Sides.svelte';

	/** A size belongs to a conversation, so no chart can answer. */
	const sized = $derived(hasSize(focus.terms));
	const all = useAnswer(() => (sized ? null : byApp()));
	const net = useAnswer(() =>
		sized
			? null
			: online({ kind: 'ranking', group_by: [PROVIDER], limit: 5, trend: true }, PROVIDER)
	);
	const partners = useAnswer(() => (sized ? null : withPartners()));
	watch(all, net, partners);
	const headline = together(net, all);
	const part = $derived(partOfAll(net.data, all.data));
	const none = $derived(headline.data?.info.coverage.status === 'none');
	const extranet = $derived(
		// What tells partners apart is kept for a shorter time, so the two can be about different periods.
		partners.data?.info.from === net.data?.info.from && partners.data && whole(partners.data.total)
			? partOfAll(partners.data, net.data)
			: null
	);
	const first = $derived(net.data ? largest(net.data) : null);
	const scope = $derived(scopeOf(focus.terms));
</script>

<svelte:head><title>Internet and cloud · flo</title></svelte:head>
<main>
	<div class={['said', { old: headline.isPlaceholderData }]}>
		<h1>
			<span class="of">{scope}:</span>
			{#if headline.error}no answer
			{:else if part}{part} of the traffic is with the Internet
			{:else if none}nothing is known of this period
			{:else if headline.data}not all of it is known{/if}
		</h1>
		<p class="lead">
			{#if headline.data && !none}{inAndOut(headline.data.total, headline.data.measure)} on average.
				{#if first}{first.name} is {percent(first.share)} of it.{/if}
				{#if extranet}Partners (extranet) are {extranet} of it.{/if}{/if}
		</p>
	</div>
	<Partial info={net.data?.info} />
	{#if sized}
		<div class="t-panel only">
			<p>A size or a duration belongs to one conversation, so no chart can show it.</p>
			<a class="control" href={focus.href('/explore/conversations')}>Open Conversations</a>
		</div>
	{:else}
		<div class="grid">
			<OverTime />
			<div class="stack">
				<Rank
					title="Providers"
					field={PROVIDER}
					name="Provider"
					note="By their published lists"
					height={170}
				/>
				<Rank title="Networks by AS number" field="far.as" name="Network" height={170} />
			</div>
			<Shares />
			<Lines />
			<WaysPanel />
			<Exits />
			<Sides />
			<Servers />
		</div>
	{/if}
</main>

<style>
	.said {
		min-height: 76px;
		margin-bottom: 20px;
	}
	.lead {
		min-height: 21px;
	}
	.old {
		opacity: 0.6;
		transition: opacity 160ms var(--ease);
	}
	.only {
		display: grid;
		justify-items: center;
		gap: 12px;
		padding: 64px 16px;
		border-radius: min(var(--radius-small), 8px);
	}
	.only p {
		margin: 0;
		color: var(--ink-secondary);
	}
	.control {
		text-decoration: none;
	}
</style>
